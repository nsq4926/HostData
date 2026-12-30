import { useCallback, useEffect, useState } from 'preact/hooks';
import { getCatalog, getHealth } from './api.js';
import { useLocalStorage, useNow, usePolling, useRoute } from './hooks.js';
import { Icon } from './icons.jsx';
import { Overview } from './pages/Overview.jsx';
import { Fan } from './pages/Fan.jsx';
import { Processes } from './pages/Processes.jsx';
import { Hardware } from './pages/Hardware.jsx';
import { Logs } from './pages/Logs.jsx';

const NAV = [
  { path: '/', label: '总览', icon: 'overview', desc: '主机运行状态、资源趋势与关键指标' },
  { path: '/fan', label: '风扇控制', icon: 'fan', desc: '自动曲线、手动调速与固件模式' },
  { path: '/processes', label: '进程', icon: 'processes', desc: '实时进程资源占用与明细' },
  { path: '/hardware', label: '硬件与存储', icon: 'chip', desc: '温度传感器、核显、NVMe 与磁盘' },
  { path: '/logs', label: '系统日志', icon: 'logs', desc: '系统日志实时查询与关键服务' },
];

function Clock() {
  const now = useNow(1000);
  return <div className="live-clock">{now.toLocaleTimeString('zh-CN', { hour12: false })}</div>;
}

function ToastHost({ toasts, dismiss }) {
  return (
    <div className="toast-wrap">
      {toasts.map((t) => (
        <div key={t.id} className={`toast ${t.type}`} onClick={() => dismiss(t.id)}>
          <Icon name={t.type === 'err' ? 'alert' : 'check'} size={16} />
          <span>{t.message}</span>
        </div>
      ))}
    </div>
  );
}

export function App() {
  const [theme, setTheme] = useLocalStorage('hostdata-theme', 'dark');
  const [path, navigate] = useRoute();
  const [sidebarOpen, setSidebarOpen] = useState(false);
  const [catalog, setCatalog] = useState(null);
  const [catalogError, setCatalogError] = useState('');
  const [toasts, setToasts] = useState([]);

  const health = usePolling(getHealth, 10000, []);
  const notify = useCallback((message, type = 'ok') => {
    const id = Date.now() + Math.random();
    setToasts((list) => [...list, { id, message, type }]);
    setTimeout(() => setToasts((list) => list.filter((t) => t.id !== id)), 4200);
  }, []);

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
  }, [theme]);

  useEffect(() => {
    if (!sidebarOpen) return;
    const onKey = (e) => {
      if (e.key === 'Escape') setSidebarOpen(false);
    };
    window.addEventListener('keydown', onKey);
    const prev = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      window.removeEventListener('keydown', onKey);
      document.body.style.overflow = prev;
    };
  }, [sidebarOpen]);

  useEffect(() => {
    let alive = true;
    getCatalog()
      .then((c) => {
        if (alive) {
          setCatalog(c);
          setCatalogError('');
        }
      })
      .catch((e) => {
        if (alive) setCatalogError(e?.message || String(e));
      });
    return () => {
      alive = false;
    };
  }, []);

  const current = NAV.find((n) => n.path === path) || NAV[0];
  const go = (p) => {
    navigate(p);
    setSidebarOpen(false);
  };

  const pageProps = { catalog, catalogError, health, theme, navigate: go, notify };
  let page = <Overview {...pageProps} />;
  if (path === '/fan') page = <Fan {...pageProps} />;
  else if (path === '/processes') page = <Processes {...pageProps} />;
  else if (path === '/hardware') page = <Hardware {...pageProps} />;
  else if (path === '/logs') page = <Logs {...pageProps} />;

  const ndOk = health.data?.netdata?.ok;
  const ccOk = health.data?.coolercontrol?.ok;
  const hostName = catalog?.host?.hostname || health.data?.netdata?.hostname || 'localhost';

  return (
    <div className="app-shell">
      <aside className={`sidebar ${sidebarOpen ? 'open' : ''}`}>
        <div className="brand">
          <div className="brand-mark">
            <Icon name="fan" size={22} stroke={1.9} />
          </div>
          <div>
            <div className="brand-name">HostData</div>
            <div className="brand-sub">主机监控 · 温控中心</div>
          </div>
          <button
            type="button"
            className="icon-btn sidebar-close"
            onClick={() => setSidebarOpen(false)}
            aria-label="关闭菜单"
          >
            <Icon name="close" size={16} />
          </button>
        </div>
        <div className="nav-label">监控与控制</div>
        <nav className="nav">
          {NAV.map((item) => (
            <a
              key={item.path}
              href={item.path}
              className={`nav-item ${path === item.path ? 'active' : ''}`}
              onClick={(e) => {
                e.preventDefault();
                go(item.path);
              }}
            >
              <Icon name={item.icon} />
              <span>{item.label}</span>
            </a>
          ))}
        </nav>
        <div className="sidebar-footer">
          <div className="conn-pill">
            <span className={`dot ${ndOk ? 'ok' : health.data ? 'bad' : ''}`} />
            <span>Netdata 采集</span>
            <span className="meta">{ndOk ? '在线' : health.data ? '离线' : '…'}</span>
          </div>
          <div className="conn-pill">
            <span className={`dot ${ccOk ? 'ok' : health.data ? 'bad' : ''}`} />
            <span>CoolerControl</span>
            <span className="meta">{ccOk ? '在线' : health.data ? '离线' : '…'}</span>
          </div>
          <div className="sidebar-version">
            <span>{hostName}</span>
            <span>v1.0</span>
          </div>
        </div>
      </aside>

      <div className="main">
        <header className="topbar">
          <button className="icon-btn mobile-top" onClick={() => setSidebarOpen((v) => !v)} aria-label="菜单">
            <Icon name="menu" />
          </button>
          <div className="topbar-title">
            <h1>{current.label}</h1>
            <p>{current.desc}</p>
          </div>
          <div className="topbar-right">
            <Clock />
            <button
              className="icon-btn"
              onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}
              aria-label="切换主题"
              title={theme === 'dark' ? '切换到浅色主题' : '切换到深色主题'}
            >
              <Icon name={theme === 'dark' ? 'sun' : 'moon'} />
            </button>
          </div>
        </header>
        <main className="content">{page}</main>
      </div>
      {sidebarOpen && <div className="sidebar-overlay" onClick={() => setSidebarOpen(false)} />}
      <ToastHost toasts={toasts} dismiss={(id) => setToasts((list) => list.filter((t) => t.id !== id))} />
    </div>
  );
}
