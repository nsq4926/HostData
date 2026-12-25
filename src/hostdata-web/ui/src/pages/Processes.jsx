import { useMemo, useState } from 'preact/hooks';
import { getProcesses } from '../api.js';
import { usePolling } from '../hooks.js';
import { Icon } from '../icons.jsx';
import { fmtUnits, fmtUptime } from '../format.js';

const SORTS = [
  { key: 'cpu', label: 'CPU 占用' },
  { key: 'mem', label: '内存占用' },
  { key: 'disk_read', label: '磁盘读' },
  { key: 'disk_write', label: '磁盘写' },
  { key: 'name', label: '名称' },
  { key: 'pid', label: 'PID' },
];

const CATEGORY_ZH = {
  system: '系统',
  kernel: '内核',
  netdata: 'Netdata',
  agent_sd: '服务发现',
  desktop: '桌面应用',
  'apps.plugin': '采集插件',
  'go.d.plugin': '采集插件',
  user: '用户进程',
  cron: '计划任务',
  ssh: 'SSH',
  docker: 'Docker',
  package: '包管理',
  packagemanager: '包管理',
  build: '构建工具',
  backup: '备份',
  dhcp: 'DHCP',
  web: 'Web 服务',
  python: 'Python',
  java: 'Java',
  other: '其他',
};

function categoryLabel(c) {
  if (!c) return '—';
  return CATEGORY_ZH[c] || c;
}

function avatarText(p) {
  const s = (p.cmd || p.name || '?').trim();
  return s.slice(0, 2).toUpperCase();
}

export function Processes({ notify }) {
  const [sort, setSort] = useState('cpu');
  const [limit, setLimit] = useState(100);
  const [search, setSearch] = useState('');
  const [expanded, setExpanded] = useState(null);
  const poll = usePolling(() => getProcesses(sort, limit), 2000, [sort, limit]);
  const rows = poll.data?.rows || [];

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return rows;
    return rows.filter((p) =>
      [p.cmd, p.name, p.cmdline, p.user, p.category, String(p.pid)].some((v) => (v || '').toLowerCase().includes(q))
    );
  }, [rows, search]);

  const totals = useMemo(() => {
    let cpu = 0;
    let mem = 0;
    for (const p of filtered) {
      cpu += p.cpu || 0;
      mem += p.resident || 0;
    }
    return { cpu, mem };
  }, [filtered]);

  const sortLabel = SORTS.find((s) => s.key === sort)?.label || sort;

  return (
    <>
      {poll.error && !poll.data && (
        <div className="error-banner">
          <Icon name="alert" size={16} />
          <span>无法获取进程数据：{poll.error}</span>
        </div>
      )}

      <div className="grid grid-4">
        <div className="card stat-card" style={{ minHeight: '104px' }}>
          <div className="stat-main">
            <div className="stat-label">
              <Icon name="processes" size={14} />
              <span>进程总数</span>
            </div>
            <div className="stat-value">{poll.data?.total ?? '—'}</div>
            <div className="stat-desc">显示 {filtered.length} 个 · 按{sortLabel}排序</div>
          </div>
        </div>
        <div className="card stat-card" style={{ minHeight: '104px' }}>
          <div className="stat-main">
            <div className="stat-label">
              <Icon name="cpu" size={14} />
              <span>当前列表 CPU 合计</span>
            </div>
            <div className="stat-value">
              {totals.cpu.toFixed(1)}
              <span className="unit">%</span>
            </div>
            <div className="stat-desc">100% = 1 个核心</div>
          </div>
        </div>
        <div className="card stat-card" style={{ minHeight: '104px' }}>
          <div className="stat-main">
            <div className="stat-label">
              <Icon name="memory" size={14} />
              <span>当前列表内存合计</span>
            </div>
            <div className="stat-value">{fmtUnits(totals.mem, 'MiB')}</div>
            <div className="stat-desc">常驻内存（RSS）之和</div>
          </div>
        </div>
        <div className="card stat-card" style={{ minHeight: '104px' }}>
          <div className="stat-main">
            <div className="stat-label">
              <Icon name="clock" size={14} />
              <span>刷新间隔</span>
            </div>
            <div className="stat-value">2<span className="unit">秒</span></div>
            <div className="stat-desc">Netdata 进程采集实时快照</div>
          </div>
        </div>
      </div>

      <div className="card">
        <div className="card-header">
          <h3>进程列表</h3>
          <span className="sub">按 {sortLabel} · 每 2 秒刷新</span>
          <div className="spacer" />
          <div className="segmented">
            {SORTS.map((s) => (
              <button key={s.key} className={sort === s.key ? 'active' : ''} onClick={() => setSort(s.key)}>
                {s.label}
              </button>
            ))}
          </div>
        </div>
        <div className="card-body" style={{ paddingBottom: '10px' }}>
          <div className="toolbar">
            <div className="search-box">
              <Icon name="search" />
              <input
                placeholder="搜索进程名、命令行、用户或 PID…"
                value={search}
                onInput={(e) => setSearch(e.currentTarget.value)}
              />
            </div>
            <select className="select" style={{ width: 'auto' }} value={limit} onChange={(e) => setLimit(Number(e.currentTarget.value))}>
              <option value={50}>显示 50 条</option>
              <option value={100}>显示 100 条</option>
              <option value={200}>显示 200 条</option>
            </select>
          </div>
        </div>
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th style={{ width: '74px' }}>PID</th>
                <th>进程</th>
                <th>用户</th>
                <th>分类</th>
                <th>CPU</th>
                <th>内存</th>
                <th>磁盘读</th>
                <th>磁盘写</th>
                <th>线程</th>
                <th>运行时间</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((p) => (
                <>
                  <tr
                    key={p.pid}
                    className="expandable"
                    onClick={() => setExpanded(expanded === p.pid ? null : p.pid)}
                    title={p.cmdline || p.cmd}
                  >
                    <td className="mono">{p.pid}</td>
                    <td>
                      <div className="proc-name">
                        <span className="proc-avatar">{avatarText(p)}</span>
                        <div className="txt">
                          <div className="cmd">{p.cmd || p.name || '—'}</div>
                          <div className="sub">{p.cmdline || p.name || ''}</div>
                        </div>
                      </div>
                    </td>
                    <td>{p.user || '—'}</td>
                    <td style={{ color: 'var(--muted)' }}>{categoryLabel(p.category)}</td>
                    <td>
                      <div className="bar-cell">
                        <div className="meter">
                          <span style={{ width: `${Math.min(100, Math.max(0, (p.cpu / 100) * 100))}%` }} />
                        </div>
                        <span className="v num">{p.cpu.toFixed(1)}%</span>
                      </div>
                    </td>
                    <td>
                      <div className="num">{fmtUnits(p.resident, 'MiB')}</div>
                      <div style={{ fontSize: '10.5px', color: 'var(--muted)' }}>
                        {p.mem_pct != null ? `${Number(p.mem_pct).toFixed(1)}%` : ''}
                      </div>
                    </td>
                    <td className="num">{fmtUnits(p.disk_read, 'KiB/s')}</td>
                    <td className="num">{fmtUnits(p.disk_write, 'KiB/s')}</td>
                    <td className="num">{Math.round(p.threads || 0)}</td>
                    <td className="num">{fmtUptime(p.uptime)}</td>
                  </tr>
                  {expanded === p.pid && (
                    <tr key={`${p.pid}-detail`} className="expand-row">
                      <td colSpan={10}>
                        <div className="cmdline">
                          <strong>命令行：</strong>
                          {p.cmdline || p.cmd}
                        </div>
                        <div style={{ display: 'flex', gap: '18px', flexWrap: 'wrap', marginTop: '8px', fontSize: '11.5px', color: 'var(--muted)' }}>
                          <span>虚拟内存：{fmtUnits(p.virtual, 'MiB')}</span>
                          <span>共享内存：{fmtUnits(p.shared, 'MiB')}</span>
                          <span>Swap：{fmtUnits(p.swap, 'MiB')}</span>
                          <span>物理读：{fmtUnits(p.phys_read, 'KiB/s')}</span>
                          <span>物理写：{fmtUnits(p.phys_write, 'KiB/s')}</span>
                          <span>自愿上下文切换：{Math.round(p.vol_ctx || 0)}/s</span>
                          <span>非自愿上下文切换：{Math.round(p.invol_ctx || 0)}/s</span>
                        </div>
                      </td>
                    </tr>
                  )}
                </>
              ))}
              {filtered.length === 0 && (
                <tr>
                  <td colSpan={10}>
                    <div className="empty">
                      {poll.loading ? '正在加载进程数据…' : '没有匹配的进程'}
                    </div>
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
    </>
  );
}
