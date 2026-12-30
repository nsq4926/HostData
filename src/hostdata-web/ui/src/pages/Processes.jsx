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

const KIND_LABEL = {
  service: '服务',
  app: '软件',
  kernel: '内核',
  container: '容器',
};

function categoryLabel(c) {
  if (!c) return '—';
  return CATEGORY_ZH[c] || c;
}

function kindLabel(k) {
  return KIND_LABEL[k] || '软件';
}

function groupSub(group) {
  if (group.units.length) return group.units.join(' · ');
  switch (group.kind) {
    case 'kernel':
      return '内核线程与工作队列';
    case 'container':
      return 'Docker 容器进程';
    case 'service':
      return '系统服务进程';
    default:
      return '按软件归组的进程';
  }
}

function avatarText(p) {
  const s = (p.cmd || p.name || '?').trim();
  return s.slice(0, 2).toUpperCase();
}

function groupAvatar(name) {
  const s = String(name || '?').trim();
  return s.slice(0, 2).toUpperCase();
}

function procMatches(p, q) {
  return [p.cmd, p.name, p.cmdline, p.user, p.category, String(p.pid), p.group_name, p.unit]
    .some((v) => (v || '').toLowerCase().includes(q));
}

function processSortValue(p, sort) {
  switch (sort) {
    case 'mem':
      return p.resident || 0;
    case 'disk_read':
      return p.disk_read || 0;
    case 'disk_write':
      return p.disk_write || 0;
    case 'pid':
      return p.pid || 0;
    case 'name':
      return String(p.cmd || p.name || '').toLowerCase();
    case 'cpu':
    default:
      return p.cpu || 0;
  }
}

function buildGroups(rows) {
  const map = new Map();
  for (const p of rows) {
    const key = p.group_key || `pid:${p.pid}`;
    let g = map.get(key);
    if (!g) {
      g = {
        key,
        name: p.group_name || p.cmd || p.name || '未知进程',
        kind: p.group_kind || 'app',
        procs: [],
        units: new Set(),
        users: new Set(),
        cpu: 0,
        resident: 0,
        mem_pct: 0,
        disk_read: 0,
        disk_write: 0,
        threads: 0,
        minPid: p.pid,
      };
      map.set(key, g);
    }
    g.procs.push(p);
    if (p.unit) g.units.add(p.unit);
    if (p.user) g.users.add(p.user);
    g.cpu += p.cpu || 0;
    g.resident += p.resident || 0;
    g.mem_pct += p.mem_pct || 0;
    g.disk_read += p.disk_read || 0;
    g.disk_write += p.disk_write || 0;
    g.threads += p.threads || 0;
    if (p.pid < g.minPid) g.minPid = p.pid;
  }
  return Array.from(map.values(), (g) => ({
    ...g,
    units: Array.from(g.units),
    users: Array.from(g.users),
  }));
}

function sortGroups(groups, sort) {
  const desc = sort !== 'name' && sort !== 'pid';
  const groupValue = (g) => {
    switch (sort) {
      case 'name':
        return g.name.toLowerCase();
      case 'pid':
        return g.minPid;
      case 'mem':
        return g.resident;
      case 'disk_read':
        return g.disk_read;
      case 'disk_write':
        return g.disk_write;
      case 'cpu':
      default:
        return g.cpu;
    }
  };
  const out = groups.map((g) => {
    const procs = [...g.procs].sort((a, b) => {
      const av = processSortValue(a, sort);
      const bv = processSortValue(b, sort);
      if (av === bv) return (a.pid || 0) - (b.pid || 0);
      if (sort === 'name') return av.localeCompare(bv, 'zh-CN');
      return desc ? bv - av : av - bv;
    });
    return { ...g, procs };
  });
  out.sort((a, b) => {
    const av = groupValue(a);
    const bv = groupValue(b);
    if (av === bv) return a.name.localeCompare(b.name, 'zh-CN');
    if (sort === 'name') return av.localeCompare(bv, 'zh-CN');
    return desc ? bv - av : av - bv;
  });
  return out;
}

function MetricBar({ value }) {
  return (
    <div className="bar-cell">
      <div className="meter">
        <span style={{ width: `${Math.min(100, Math.max(0, value || 0))}%` }} />
      </div>
      <span className="v num">{(value || 0).toFixed(1)}%</span>
    </div>
  );
}

function ProcessDetail({ p }) {
  return (
    <div className="proc-detail">
      <div className="cmdline">
        <strong>命令行：</strong>
        {p.cmdline || p.cmd}
      </div>
      <div className="proc-detail-grid">
        <span>虚拟内存：{fmtUnits(p.virtual, 'MiB')}</span>
        <span>共享内存：{fmtUnits(p.shared, 'MiB')}</span>
        <span>Swap：{fmtUnits(p.swap, 'MiB')}</span>
        <span>物理读：{fmtUnits(p.phys_read, 'KiB/s')}</span>
        <span>物理写：{fmtUnits(p.phys_write, 'KiB/s')}</span>
        <span>自愿上下文切换：{Math.round(p.vol_ctx || 0)}/s</span>
        <span>非自愿上下文切换：{Math.round(p.invol_ctx || 0)}/s</span>
        {p.unit && <span>服务单元：{p.unit}</span>}
      </div>
    </div>
  );
}

function GroupRow({ group, open, searching, onToggle }) {
  const userText =
    group.users.length === 0
      ? '—'
      : group.users.length === 1
        ? group.users[0]
        : `${group.users.length} 个用户`;
  const toggle = () => {
    if (!searching) onToggle(group.key);
  };
  return (
    <div
      className={`proc-row proc-group-row kind-${group.kind} ${open ? 'open' : ''}`}
      role="button"
      tabIndex={0}
      aria-expanded={open}
      title={searching ? '搜索时自动展开匹配分组' : open ? '收起分组' : '展开分组'}
      onClick={toggle}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          toggle();
        }
      }}
    >
      <div className="c-name">
        <span className={`proc-chevron ${open ? 'open' : ''}`}>
          <Icon name="chevron" size={14} />
        </span>
        <span className={`proc-avatar group ${group.kind}`}>{groupAvatar(group.name)}</span>
        <div className="txt">
          <div className="cmd">
            <span className="group-name">{group.name}</span>
            <span className={`kind-tag ${group.kind}`}>{kindLabel(group.kind)}</span>
          </div>
          <div className="sub">{groupSub(group)}</div>
        </div>
        <span className="grp-count">{group.procs.length} 个进程</span>
      </div>
      <div className="c-pid">
        <span className="cell-label">PID</span>—
      </div>
      <div className="c-user">
        <span className="cell-label">用户</span>
        {userText}
      </div>
      <div className="c-kind">
        <span className="cell-label">类型</span>
        {kindLabel(group.kind)}
      </div>
      <div className="c-cpu">
        <span className="cell-label">CPU</span>
        <MetricBar value={group.cpu} />
      </div>
      <div className="c-mem">
        <span className="cell-label">内存</span>
        <div className="num">{fmtUnits(group.resident, 'MiB')}</div>
        <div className="cell-sub">{group.mem_pct.toFixed(1)}%</div>
      </div>
      <div className="c-r">
        <span className="cell-label">磁盘读</span>
        <span className="num">{fmtUnits(group.disk_read, 'KiB/s')}</span>
      </div>
      <div className="c-w">
        <span className="cell-label">磁盘写</span>
        <span className="num">{fmtUnits(group.disk_write, 'KiB/s')}</span>
      </div>
      <div className="c-thr">
        <span className="cell-label">线程</span>
        <span className="num">{Math.round(group.threads)}</span>
      </div>
      <div className="c-up">
        <span className="cell-label">运行时间</span>
        <span className="num">—</span>
      </div>
    </div>
  );
}

export function Processes({ notify }) {
  const [sort, setSort] = useState('cpu');
  const [search, setSearch] = useState('');
  const [expanded, setExpanded] = useState({});
  const [expandedProc, setExpandedProc] = useState(null);
  const poll = usePolling(() => getProcesses('cpu', 2000), 2000, []);
  const rows = poll.data?.rows || [];

  const allGroups = useMemo(() => buildGroups(rows), [rows]);
  const q = search.trim().toLowerCase();
  const searching = q.length > 0;

  const groups = useMemo(() => {
    if (!q) return sortGroups(allGroups, sort);
    const meta = new Map(allGroups.map((g) => [g.key, g]));
    const matchedRows = rows.filter((p) => {
      const g = meta.get(p.group_key || `pid:${p.pid}`);
      if (g) {
        if (g.name.toLowerCase().includes(q)) return true;
        if (g.units.some((u) => u.toLowerCase().includes(q))) return true;
        if (kindLabel(g.kind).includes(q)) return true;
      }
      return procMatches(p, q);
    });
    return sortGroups(buildGroups(matchedRows), sort);
  }, [allGroups, rows, q, sort]);

  const visibleCount = useMemo(() => groups.reduce((n, g) => n + g.procs.length, 0), [groups]);

  const totals = useMemo(() => {
    let cpu = 0;
    let mem = 0;
    for (const g of groups) {
      for (const p of g.procs) {
        cpu += p.cpu || 0;
        mem += p.resident || 0;
      }
    }
    return { cpu, mem };
  }, [groups]);

  const allOpen = !searching && groups.length > 0 && groups.every((g) => expanded[g.key]);
  const toggleAll = () => {
    if (searching) return;
    if (allOpen) {
      setExpanded({});
    } else {
      const next = {};
      for (const g of groups) next[g.key] = true;
      setExpanded(next);
    }
  };
  const toggleGroup = (key) => {
    setExpanded((cur) => ({ ...cur, [key]: !cur[key] }));
  };

  const sortLabel = SORTS.find((s) => s.key === sort)?.label || sort;

  return (
    <>
      {poll.error && !poll.data && (
        <div className="error-banner">
          <Icon name="alert" size={16} />
          <span>无法获取进程数据：{poll.error}</span>
        </div>
      )}

      <div className="grid grid-4 proc-stats">
        <div className="card stat-card proc-stat-card">
          <div className="stat-main">
            <div className="stat-label">
              <Icon name="processes" size={14} />
              <span>进程总数</span>
            </div>
            <div className="stat-value">{poll.data?.total ?? '—'}</div>
            <div className="stat-desc">
              共 {allGroups.length} 个分组 · 当前显示 {visibleCount} 个
            </div>
          </div>
        </div>
        <div className="card stat-card proc-stat-card">
          <div className="stat-main">
            <div className="stat-label">
              <Icon name="cpu" size={14} />
              <span>当前列表 CPU 合计</span>
            </div>
            <div className="stat-value">
              {totals.cpu.toFixed(1)}
              <span className="unit">%</span>
            </div>
            <div className="stat-desc">100% = 1 个核心 · 按{sortLabel}排序</div>
          </div>
        </div>
        <div className="card stat-card proc-stat-card">
          <div className="stat-main">
            <div className="stat-label">
              <Icon name="memory" size={14} />
              <span>当前列表内存合计</span>
            </div>
            <div className="stat-value">{fmtUnits(totals.mem, 'MiB')}</div>
            <div className="stat-desc">常驻内存（RSS）之和</div>
          </div>
        </div>
        <div className="card stat-card proc-stat-card">
          <div className="stat-main">
            <div className="stat-label">
              <Icon name="clock" size={14} />
              <span>刷新间隔</span>
            </div>
            <div className="stat-value">
              2<span className="unit">秒</span>
            </div>
            <div className="stat-desc">按软件 / 服务自动分组</div>
          </div>
        </div>
      </div>

      <div className="card proc-card">
        <div className="card-header proc-card-header">
          <div>
            <h3>进程列表</h3>
            <div className="sub">
              按 {sortLabel} · {groups.length} 个分组 / {visibleCount} 个进程
              {searching ? ' · 搜索时自动展开匹配分组' : ''}
            </div>
          </div>
          <div className="spacer" />
          <button
            type="button"
            className="btn ghost sm"
            onClick={toggleAll}
            disabled={searching || groups.length === 0}
            title={searching ? '清除搜索后可统一展开或收起' : ''}
          >
            {allOpen ? '收起全部' : '展开全部'}
          </button>
        </div>
        <div className="card-body" style={{ paddingBottom: '10px' }}>
          <div className="toolbar proc-toolbar">
            <div className="search-box">
              <Icon name="search" />
              <input
                placeholder="搜索软件、服务、进程名、命令行、用户或 PID…"
                value={search}
                onInput={(e) => setSearch(e.currentTarget.value)}
              />
            </div>
            <div className="segmented proc-sort">
              {SORTS.map((s) => (
                <button key={s.key} className={sort === s.key ? 'active' : ''} onClick={() => setSort(s.key)}>
                  {s.label}
                </button>
              ))}
            </div>
          </div>
        </div>
        <div className="proc-scroll">
          <div className="proc-head">
            <div className="c-name">进程 / 分组</div>
            <div className="c-pid">PID</div>
            <div className="c-user">用户</div>
            <div className="c-kind">分类</div>
            <div className="c-cpu">CPU</div>
            <div className="c-mem">内存</div>
            <div className="c-r">磁盘读</div>
            <div className="c-w">磁盘写</div>
            <div className="c-thr">线程</div>
            <div className="c-up">运行时间</div>
          </div>

          {groups.map((g) => {
            const open = searching || !!expanded[g.key];
            return (
              <div className="proc-group" key={g.key}>
                <GroupRow group={g} open={open} searching={searching} onToggle={toggleGroup} />
                {open && (
                  <div className="proc-members">
                    {g.procs.map((p) => {
                      const detailOpen = expandedProc === p.pid;
                      return (
                        <div className="proc-member-block" key={p.pid}>
                          <div
                            className={`proc-row proc-item-row ${detailOpen ? 'open' : ''}`}
                            onClick={() => setExpandedProc(detailOpen ? null : p.pid)}
                            title={p.cmdline || p.cmd}
                          >
                            <div className="c-name">
                              <span className="proc-indent" />
                              <span className="proc-avatar">{avatarText(p)}</span>
                              <div className="txt">
                                <div className="cmd">{p.cmd || p.name || '—'}</div>
                                <div className="sub">{p.cmdline || p.name || ''}</div>
                                <div className="sub proc-mobile-meta">
                                  PID {p.pid} · {p.user || '—'} · {categoryLabel(p.category)}
                                </div>
                              </div>
                            </div>
                            <div className="c-pid">
                              <span className="cell-label">PID</span>
                              <span className="mono">{p.pid}</span>
                            </div>
                            <div className="c-user">
                              <span className="cell-label">用户</span>
                              {p.user || '—'}
                            </div>
                            <div className="c-kind">
                              <span className="cell-label">分类</span>
                              {categoryLabel(p.category)}
                            </div>
                            <div className="c-cpu">
                              <span className="cell-label">CPU</span>
                              <MetricBar value={p.cpu} />
                            </div>
                            <div className="c-mem">
                              <span className="cell-label">内存</span>
                              <div className="num">{fmtUnits(p.resident, 'MiB')}</div>
                              <div className="cell-sub">
                                {p.mem_pct != null ? `${Number(p.mem_pct).toFixed(1)}%` : ''}
                              </div>
                            </div>
                            <div className="c-r">
                              <span className="cell-label">磁盘读</span>
                              <span className="num">{fmtUnits(p.disk_read, 'KiB/s')}</span>
                            </div>
                            <div className="c-w">
                              <span className="cell-label">磁盘写</span>
                              <span className="num">{fmtUnits(p.disk_write, 'KiB/s')}</span>
                            </div>
                            <div className="c-thr">
                              <span className="cell-label">线程</span>
                              <span className="num">{Math.round(p.threads || 0)}</span>
                            </div>
                            <div className="c-up">
                              <span className="cell-label">运行时间</span>
                              <span className="num">{fmtUptime(p.uptime)}</span>
                            </div>
                          </div>
                          {detailOpen && <ProcessDetail p={p} />}
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            );
          })}

          {groups.length === 0 && (
            <div className="empty">
              {poll.loading ? '正在加载进程数据…' : '没有匹配的软件、服务或进程'}
            </div>
          )}
        </div>
      </div>
    </>
  );
}
