import { useEffect, useMemo, useState } from 'preact/hooks';
import { callFunction, getHostData } from '../api.js';
import { usePolling } from '../hooks.js';
import { Icon } from '../icons.jsx';
import { latest, pickColumn, seriesOf, tableColumns, tableRows } from '../data.js';
import { fmtLogTime, serviceStateLabel } from '../format.js';

const RANGES = [
  { key: '15m', label: '15 分钟', sec: 900 },
  { key: '1h', label: '1 小时', sec: 3600 },
  { key: '6h', label: '6 小时', sec: 21600 },
  { key: '24h', label: '24 小时', sec: 86400 },
];

function levelOf(raw) {
  const s = String(raw ?? '').toLowerCase();
  if (!s) return 'info';
  if (['0', '1', '2', '3', 'err', 'error', 'emerg', 'alert', 'crit', 'critical'].some((x) => s === x || s.includes(x))) return 'err';
  if (['4', 'warn', 'warning'].some((x) => s === x || s.includes(x))) return 'warn';
  if (['7', 'debug'].some((x) => s === x || s.includes(x))) return 'debug';
  return 'info';
}

function levelLabel(level) {
  return level === 'err' ? '错误' : level === 'warn' ? '警告' : level === 'debug' ? '调试' : '信息';
}

const SOURCE_ZH = {
  all: '全部来源',
  'all-local-logs': '本机全部日志',
  'all-local-system-logs': '本机系统日志',
  'all-local-user-logs': '本机用户日志',
  'all-local-namespaces': '本机命名空间日志',
  'namespace-netdata': 'Netdata 命名空间',
};

function sourceLabel(s) {
  return SOURCE_ZH[s.id] || (s.name && s.name !== s.id ? s.name : SOURCE_ZH[s.id] || s.id);
}

function sourceOptionsFromInfo(info) {
  if (!info || info.status >= 400) return [];
  const rp = Array.isArray(info.required_params) ? info.required_params : [];
  const src = rp.find((p) => p && (p.id === '__logs_sources' || p.name === '__logs_sources'));
  if (!src || !Array.isArray(src.options)) return [];
  return src.options.map((o) => ({ id: o.id, name: sourceLabel({ id: o.id, name: o.name || o.id }), info: o.info || '' }));
}

export function Logs({ catalog, notify }) {
  const [range, setRange] = useState(RANGES[1]);
  const [limit, setLimit] = useState(150);
  const [source, setSource] = useState('');
  const [queryInput, setQueryInput] = useState('');
  const [query, setQuery] = useState('');
  const [sources, setSources] = useState([]);
  const [expanded, setExpanded] = useState(null);
  const [autoRefresh, setAutoRefresh] = useState(true);

  useEffect(() => {
    let alive = true;
    callFunction('systemd-journal', { info: true })
      .then((info) => {
        if (!alive) return;
        setSources(sourceOptionsFromInfo(info));
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, []);

  const buildPayload = () => {
    const payload = {
      after: -range.sec,
      before: 0,
      last: limit,
      direction: 'backward',
      data_only: false,
    };
    if (query.trim()) payload.query = query.trim();
    if (source) payload.selections = { __logs_sources: [source] };
    return payload;
  };

  const logsPoll = usePolling(
    () => callFunction('systemd-journal', buildPayload()),
    0,
    [range.sec, limit, source, query, autoRefresh]
  );

  // Manual interval because the poll should stop when auto refresh is off.
  const [tick, setTick] = useState(0);
  useEffect(() => {
    if (!autoRefresh) return;
    const t = setInterval(() => setTick((n) => n + 1), 5000);
    return () => clearInterval(t);
  }, [autoRefresh]);
  useEffect(() => {
    if (tick > 0) logsPoll.refresh();
  }, [tick]);

  const serviceIds = useMemo(
    () => (catalog?.groups?.find((g) => g.key === 'services')?.charts || []).map((c) => c.id),
    [catalog]
  );
  const servicesPoll = usePolling(() => getHostData(serviceIds, 120, 2), 5000, [serviceIds.join(',')]);
  const services = useMemo(() => {
    const charts = catalog?.groups?.find((g) => g.key === 'services')?.charts || [];
    return charts.map((c) => {
      const s = seriesOf(servicesPoll.data, c.id);
      let state = 'inactive';
      for (const st of ['failed', 'active', 'activating', 'deactivating']) {
        if (latest(s, st) > 0.5) {
          state = st;
          break;
        }
      }
      return { id: c.id, label: c.label, state };
    });
  }, [catalog, servicesPoll.data]);

  const env = logsPoll.data;
  const cols = useMemo(() => tableColumns(env), [env]);
  const msgCol = useMemo(() => pickColumn(cols, ['message', 'msg', 'MESSAGE']), [cols]);
  const tsCol = useMemo(() => pickColumn(cols, ['timestamp', 'time', '__timestamp']), [cols]);
  const prioCol = useMemo(() => pickColumn(cols, ['priority', 'level', 'severity']), [cols]);
  const identCol = useMemo(() => pickColumn(cols, ['syslog_identifier', 'identifier', 'comm', 'source']), [cols]);
  const unitCol = useMemo(() => pickColumn(cols, ['unit', '_systemd_unit']), [cols]);

  const entries = useMemo(() => {
    if (!env || env.status >= 400 || !Array.isArray(env.data)) return [];
    const rows = tableRows(env);
    return rows.map((row, i) => {
      const rawMsg = msgCol ? row[msgCol.key] : '';
      const rawTs = tsCol ? row[tsCol.key] : '';
      const rawPrio = prioCol ? row[prioCol.key] : '';
      const ident = identCol ? row[identCol.key] : '';
      const unit = unitCol ? row[unitCol.key] : '';
      return {
        i,
        row,
        message: rawMsg == null ? '' : String(rawMsg),
        ts: rawTs,
        level: levelOf(rawPrio),
        prio: rawPrio,
        ident: ident == null ? '' : String(ident),
        unit: unit == null ? '' : String(unit),
      };
    });
  }, [env, msgCol, tsCol, prioCol, identCol, unitCol]);

  const errorMsg =
    logsPoll.error ||
    (env && env.status >= 400 ? env.errorMessage || env.message || `日志查询失败 (${env.status})` : '') ||
    (env && env.errorMessage ? env.errorMessage : '');

  const submitSearch = (e) => {
    e.preventDefault();
    setQuery(queryInput);
  };

  return (
    <>
      <div className="card card-pad">
        <div style={{ display: 'flex', gap: '12px', flexWrap: 'wrap', alignItems: 'flex-end' }}>
          <div className="field" style={{ flex: '1 1 280px' }}>
            <label>搜索日志</label>
            <form onSubmit={submitSearch} style={{ display: 'flex', gap: '8px' }}>
              <div className="search-box" style={{ flex: 1 }}>
                <Icon name="search" />
                <input
                  placeholder="输入关键字后回车，例如 错误、风扇、systemd…"
                  value={queryInput}
                  onInput={(e) => setQueryInput(e.currentTarget.value)}
                />
              </div>
              <button className="btn" type="submit">搜索</button>
              {query && (
                <button
                  className="btn ghost"
                  type="button"
                  onClick={() => {
                    setQuery('');
                    setQueryInput('');
                  }}
                >
                  清除
                </button>
              )}
            </form>
          </div>
          <div className="field">
            <label>日志来源</label>
            <select className="select" style={{ minWidth: '180px' }} value={source} onChange={(e) => setSource(e.currentTarget.value)}>
              <option value="">全部来源</option>
              {sources.map((s) => (
                <option key={s.id} value={s.id} title={s.info}>
                  {s.name}
                </option>
              ))}
            </select>
          </div>
          <div className="field">
            <label>时间范围</label>
            <div className="segmented">
              {RANGES.map((r) => (
                <button key={r.key} className={range.key === r.key ? 'active' : ''} onClick={() => setRange(r)}>
                  {r.label}
                </button>
              ))}
            </div>
          </div>
          <div className="field">
            <label>条数</label>
            <select className="select" style={{ width: '96px' }} value={limit} onChange={(e) => setLimit(Number(e.currentTarget.value))}>
              <option value={100}>100</option>
              <option value={150}>150</option>
              <option value={300}>300</option>
              <option value={500}>500</option>
            </select>
          </div>
          <button
            className={`btn ${autoRefresh ? 'primary' : ''}`}
            onClick={() => setAutoRefresh((v) => !v)}
            title="每 5 秒自动刷新"
          >
            <Icon name="refresh" size={14} /> {autoRefresh ? '自动刷新中' : '自动刷新已关'}
          </button>
          <button className="btn" onClick={() => logsPoll.refresh()}>
            <Icon name="refresh" size={14} /> 刷新
          </button>
        </div>
      </div>

      {errorMsg && (
        <div className="error-banner">
          <Icon name="alert" size={16} />
          <span>{errorMsg}</span>
        </div>
      )}

      <div className="grid grid-3">
        <div className="card span-2">
          <div className="card-header">
            <h3>系统日志</h3>
            <span className="sub">
              {env?.data?.length ?? 0} 条 · 最近 {range.label}
              {env?.partial ? ' · 结果已截断' : ''}
            </span>
            <div className="spacer" />
            {env?.message && <span className="pill warn">{env.message}</span>}
            <span className="pill info">系统日志</span>
          </div>
          <div className="log-list" style={{ maxHeight: '680px', overflow: 'auto' }}>
            {entries.length === 0 && (
              <div className="empty">
                {logsPoll.loading ? '正在读取 journal 日志…' : '当前条件下没有日志'}
              </div>
            )}
            {entries.map((e) => (
              <div key={e.i}>
                <div
                  className="log-row"
                  style={{ cursor: 'pointer' }}
                  onClick={() => setExpanded(expanded === e.i ? null : e.i)}
                >
                  <div className="log-time">{fmtLogTime(e.ts)}</div>
                  <div>
                    <span className={`log-level ${e.level}`}>{levelLabel(e.level)}</span>
                  </div>
                  <div className="log-msg">
                    {e.unit && e.unit !== e.ident && <span className="unit">{e.unit}</span>}
                    {e.ident && <span className="ident">{e.ident}</span>}
                    <span className="text">{e.message}</span>
                  </div>
                </div>
                {expanded === e.i && (
                  <div className="log-row" style={{ paddingTop: 0 }}>
                    <div className="log-fields">
                      {JSON.stringify(e.row, null, 2)}
                    </div>
                  </div>
                )}
              </div>
            ))}
          </div>
        </div>

        <div className="card">
          <div className="card-header">
            <h3>关键服务</h3>
            <span className="sub">系统服务运行状态</span>
          </div>
          <div className="card-body" style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
            {services.length === 0 && <div className="empty" style={{ padding: '18px' }}>暂无服务状态数据</div>}
            {services.map((s) => (
              <div key={s.id} className="svc-item" style={{ padding: '9px 11px' }}>
                <span className={`dot ${s.state}`} />
                <span className="name">{s.label}</span>
                <span className="state">{serviceStateLabel(s.state)}</span>
              </div>
            ))}
            <div className="note" style={{ marginTop: '6px' }}>
              已移除 Netdata 云端登录限制，日志与系统函数由 HostData 本地网关直接访问采集服务。
            </div>
          </div>
        </div>
      </div>
    </>
  );
}
