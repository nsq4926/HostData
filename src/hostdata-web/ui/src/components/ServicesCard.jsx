import { useState } from 'preact/hooks';
import { getServices } from '../api.js';
import { usePolling } from '../hooks.js';
import { Icon } from '../icons.jsx';
import { serviceStateLabel } from '../format.js';

function fmtAddress(addr) {
  if (!addr || addr === '0.0.0.0' || addr === '::' || addr === '*') return '';
  if (addr.includes(':')) {
    return addr.length > 18 ? `[${addr.slice(0, 8)}…${addr.slice(-4)}]` : `[${addr}]`;
  }
  return addr;
}

function fmtPort(p) {
  const host = fmtAddress(p.address);
  const proto = p.proto === 'udp' ? '/udp' : '';
  return `${host ? `${host}:` : ':'}${p.port}${proto}`;
}

function ServiceRow({ service }) {
  const s = service;
  const kindTag = s.kind === 'docker' ? 'Docker' : s.kind === 'process' ? '进程' : '';
  const title = s.description || s.unit || s.name;
  return (
    <div className={`svc-item ${s.category === 'system' ? 'system' : ''}`}>
      <span className={`dot ${s.state}`} />
      <div className="svc-main">
        <div className="svc-title">
          {s.web_url ? (
            <a
              className="name svc-link"
              href={s.web_url}
              target="_blank"
              rel="noopener noreferrer"
              title={`${title} · 打开 ${s.web_url}`}
            >
              <span>{s.name}</span>
              <Icon name="external" size={12} />
            </a>
          ) : (
            <span className="name" title={title}>
              {s.name}
            </span>
          )}
          {kindTag && <span className="svc-tag">{kindTag}</span>}
        </div>
        {s.ports?.length > 0 && (
          <div className="svc-ports">
            {s.ports.map((p, i) => {
              const label = fmtPort(p);
              const portTitle = `${p.address}:${p.port}/${p.proto}${p.web_url ? ` · ${p.web_url}` : ''}`;
              return p.web_url ? (
                <a
                  key={`${p.proto}-${p.port}-${i}`}
                  className="svc-port web"
                  href={p.web_url}
                  target="_blank"
                  rel="noopener noreferrer"
                  title={portTitle}
                >
                  {label}
                </a>
              ) : (
                <span key={`${p.proto}-${p.port}-${i}`} className="svc-port" title={portTitle}>
                  {label}
                </span>
              );
            })}
          </div>
        )}
      </div>
      <span className="state">{serviceStateLabel(s.state)}</span>
    </div>
  );
}

export function ServicesCard({ footer }) {
  const poll = usePolling(getServices, 8000, []);
  const [showSystem, setShowSystem] = useState(false);
  const all = poll.data?.services || [];
  const thirdParty = all.filter((s) => s.category !== 'system');
  const system = all.filter((s) => s.category === 'system');

  return (
    <div className="card">
      <div className="card-header" style={{ flexWrap: 'wrap' }}>
        <h3>关键服务</h3>
        <span className="sub">{thirdParty.length} 个第三方服务</span>
        {system.length > 0 && (
          <button
            type="button"
            className="btn ghost sm svc-toggle"
            onClick={() => setShowSystem((v) => !v)}
            title={showSystem ? '隐藏系统基础服务' : '展开系统基础服务'}
          >
            {showSystem ? '隐藏系统服务' : `显示系统服务 (${system.length})`}
          </button>
        )}
      </div>
      <div className="card-body" style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
        {!poll.data && !poll.error && <div className="empty" style={{ padding: '18px' }}>正在发现服务…</div>}
        {!poll.data && poll.error && (
          <div className="empty" style={{ padding: '18px' }}>服务发现失败：{poll.error}</div>
        )}
        {poll.data && poll.error && (
          <div className="note" style={{ color: 'var(--amber)' }}>
            服务刷新失败，显示上次结果：{poll.error}
          </div>
        )}
        {poll.data && all.length === 0 && <div className="empty" style={{ padding: '18px' }}>暂无服务</div>}
        {thirdParty.map((s) => (
          <ServiceRow key={s.id} service={s} />
        ))}
        {showSystem && system.length > 0 && (
          <>
            <div className="svc-sep">系统基础服务</div>
            {system.map((s) => (
              <ServiceRow key={s.id} service={s} />
            ))}
          </>
        )}
        {footer}
      </div>
    </div>
  );
}
