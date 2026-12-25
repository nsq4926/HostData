import { useEffect, useMemo, useRef, useState } from 'preact/hooks';
import { controlFan, getFanOverview } from '../api.js';
import { usePolling } from '../hooks.js';
import { Icon } from '../icons.jsx';
import { fmtUnits, tempLabelZh, tempTone } from '../format.js';

const PRESETS = [
  {
    key: 'silent',
    label: '静音',
    desc: '低温低转速，适合日常轻负载',
    points: [
      [30, 20],
      [45, 28],
      [60, 45],
      [70, 65],
      [80, 100],
    ],
  },
  {
    key: 'balanced',
    label: '均衡',
    desc: '散热与噪音兼顾，推荐日常使用',
    points: [
      [30, 25],
      [45, 35],
      [60, 60],
      [70, 80],
      [80, 100],
    ],
  },
  {
    key: 'performance',
    label: '性能',
    desc: '更积极地提升转速，适合高负载',
    points: [
      [30, 40],
      [45, 55],
      [55, 75],
      [65, 100],
      [80, 100],
    ],
  },
];

const X_MIN = 20;
const X_MAX = 95;
const MARGIN = { left: 46, right: 18, top: 18, bottom: 34 };
const VB_W = 800;
const VB_H = 340;
const PLOT_W = VB_W - MARGIN.left - MARGIN.right;
const PLOT_H = VB_H - MARGIN.top - MARGIN.bottom;

function clamp(v, lo, hi) {
  return Math.max(lo, Math.min(hi, v));
}

function xOf(temp) {
  return MARGIN.left + ((clamp(temp, X_MIN, X_MAX) - X_MIN) / (X_MAX - X_MIN)) * PLOT_W;
}

function yOf(duty) {
  return MARGIN.top + PLOT_H - (clamp(duty, 0, 100) / 100) * PLOT_H;
}

function tempOfX(x) {
  return X_MIN + ((x - MARGIN.left) / PLOT_W) * (X_MAX - X_MIN);
}

function dutyOfY(y) {
  return ((MARGIN.top + PLOT_H - y) / PLOT_H) * 100;
}

function normalizeCurve(points) {
  const arr = (points || [])
    .map((p) => [Math.round(Number(p[0]) * 2) / 2, Math.round(Number(p[1]))])
    .filter((p) => Number.isFinite(p[0]) && Number.isFinite(p[1]));
  arr.sort((a, b) => a[0] - b[0]);
  return arr.length >= 2 ? arr : PRESETS[1].points.map((p) => [...p]);
}

function FanDial({ rpm, duty, maxDuty = 100, mode = 'firmware' }) {
  const size = 170;
  const stroke = 12;
  const r = (size - stroke) / 2;
  const c = 2 * Math.PI * r;
  const pct = clamp((duty / (maxDuty || 100)) * 100, 0, 100);
  const dash = (pct / 100) * c;
  return (
    <div className="fan-dial">
      <svg width={size} height={size}>
        <defs>
          <linearGradient id="fanGrad" x1="0" y1="0" x2="1" y2="1">
            <stop offset="0" stop-color="#38bdf8" />
            <stop offset="1" stop-color="#2dd4bf" />
          </linearGradient>
        </defs>
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="rgba(148,163,184,0.14)" strokeWidth={stroke} />
        <circle
          cx={size / 2}
          cy={size / 2}
          r={r}
          fill="none"
          stroke="url(#fanGrad)"
          strokeWidth={stroke}
          strokeLinecap="round"
          strokeDasharray={`${dash} ${c - dash}`}
          style={{ transition: 'stroke-dasharray 0.5s ease' }}
        />
      </svg>
      <div className="fan-dial-center">
        <span className="rpm">{Math.round(rpm || 0)}</span>
        <span className="rpm-unit">RPM</span>
        <span className="duty">{mode === 'firmware' ? 'BIOS 自动' : `占空比 ${Number(duty || 0).toFixed(0)}%`}</span>
      </div>
    </div>
  );
}

function CurveEditor({ points, onChange, currentTemp }) {
  const svgRef = useRef(null);
  const dragRef = useRef(-1);
  const [hover, setHover] = useState(-1);

  const sorted = useMemo(() => normalizeCurve(points), [points]);

  const pointFromEvent = (e) => {
    const svg = svgRef.current;
    if (!svg) return null;
    const rect = svg.getBoundingClientRect();
    const x = ((e.clientX - rect.left) / rect.width) * VB_W;
    const y = ((e.clientY - rect.top) / rect.height) * VB_H;
    return [clamp(tempOfX(x), X_MIN, X_MAX), clamp(dutyOfY(y), 0, 100)];
  };

  const startDrag = (i, e) => {
    e.preventDefault();
    e.stopPropagation();
    dragRef.current = i;
    try {
      e.currentTarget.setPointerCapture(e.pointerId);
    } catch {
      // ignore
    }
  };

  const onMove = (e) => {
    const i = dragRef.current;
    if (i < 0) return;
    const p = pointFromEvent(e);
    if (!p) return;
    const next = sorted.map((q) => [...q]);
    const prevT = i > 0 ? next[i - 1][0] + 0.5 : X_MIN;
    const nextT = i < next.length - 1 ? next[i + 1][0] - 0.5 : X_MAX;
    const temp = clamp(Math.round(p[0] * 2) / 2, prevT, nextT);
    const duty = clamp(Math.round(p[1]), 0, 100);
    next[i] = [temp, duty];
    onChange(next);
  };

  const endDrag = (e) => {
    dragRef.current = -1;
    try {
      e.currentTarget.releasePointerCapture?.(e.pointerId);
    } catch {
      // ignore
    }
  };

  const addPoint = () => {
    if (sorted.length >= 10) return;
    let bestI = 0;
    let bestGap = -1;
    for (let i = 0; i < sorted.length - 1; i++) {
      const gap = sorted[i + 1][0] - sorted[i][0];
      if (gap > bestGap) {
        bestGap = gap;
        bestI = i;
      }
    }
    if (bestGap < 2) return;
    const t = Math.round(((sorted[bestI][0] + sorted[bestI + 1][0]) / 2) * 2) / 2;
    const d = Math.round((sorted[bestI][1] + sorted[bestI + 1][1]) / 2);
    const next = [...sorted.map((p) => [...p])];
    next.splice(bestI + 1, 0, [t, d]);
    onChange(next);
  };

  const removePoint = (i) => {
    if (sorted.length <= 2) return;
    const next = sorted.filter((_, idx) => idx !== i).map((p) => [...p]);
    onChange(next);
  };

  const updatePoint = (i, idx, raw) => {
    const v = Number(raw);
    if (!Number.isFinite(v)) return;
    const next = sorted.map((p) => [...p]);
    if (idx === 0) {
      const lo = i > 0 ? next[i - 1][0] + 0.5 : X_MIN;
      const hi = i < next.length - 1 ? next[i + 1][0] - 0.5 : X_MAX;
      next[i][0] = clamp(Math.round(v * 2) / 2, lo, hi);
    } else {
      next[i][1] = clamp(Math.round(v), 0, 100);
    }
    onChange(next);
  };

  const linePoints = sorted.map(([t, d]) => `${xOf(t).toFixed(1)},${yOf(d).toFixed(1)}`).join(' ');
  const areaPoints = `${xOf(sorted[0][0]).toFixed(1)},${yOf(0).toFixed(1)} ${linePoints} ${xOf(sorted[sorted.length - 1][0]).toFixed(1)},${yOf(0).toFixed(1)}`;
  const gridTemps = [20, 30, 40, 50, 60, 70, 80, 90];
  const gridDuties = [0, 25, 50, 75, 100];
  const activeIdx = hover >= 0 ? hover : dragRef.current;

  return (
    <div>
      <div className="curve-wrap">
        <svg
          ref={svgRef}
          viewBox={`0 0 ${VB_W} ${VB_H}`}
          preserveAspectRatio="none"
          onPointerMove={onMove}
          onPointerUp={endDrag}
          onPointerCancel={endDrag}
          onPointerLeave={() => setHover(-1)}
        >
          <defs>
            <linearGradient id="curveFill" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0" stop-color="#38bdf8" stop-opacity="0.32" />
              <stop offset="1" stop-color="#38bdf8" stop-opacity="0.02" />
            </linearGradient>
          </defs>

          {gridDuties.map((d) => (
            <g key={`d-${d}`}>
              <line
                x1={MARGIN.left}
                x2={VB_W - MARGIN.right}
                y1={yOf(d)}
                y2={yOf(d)}
                stroke="rgba(148,163,184,0.12)"
                strokeDasharray={d === 0 ? '' : '3 5'}
              />
              <text x={MARGIN.left - 8} y={yOf(d) + 4} text-anchor="end" fill="#7e90a9" font-size="11">
                {d}%
              </text>
            </g>
          ))}
          {gridTemps.map((t) => (
            <g key={`t-${t}`}>
              <line
                x1={xOf(t)}
                x2={xOf(t)}
                y1={MARGIN.top}
                y2={VB_H - MARGIN.bottom}
                stroke="rgba(148,163,184,0.09)"
                strokeDasharray="3 5"
              />
              <text x={xOf(t)} y={VB_H - 12} text-anchor="middle" fill="#7e90a9" font-size="11">
                {t}°
              </text>
            </g>
          ))}

          {currentTemp != null && currentTemp >= X_MIN && currentTemp <= X_MAX && (
            <g>
              <line
                x1={xOf(currentTemp)}
                x2={xOf(currentTemp)}
                y1={MARGIN.top}
                y2={VB_H - MARGIN.bottom}
                stroke="#fbbf24"
                strokeWidth="1.2"
                strokeDasharray="5 4"
              />
              <rect
                x={clamp(xOf(currentTemp) - 32, MARGIN.left, VB_W - MARGIN.right - 64)}
                y={MARGIN.top + 2}
                width="64"
                height="20"
                rx="6"
                fill="rgba(251,191,36,0.14)"
                stroke="rgba(251,191,36,0.4)"
              />
              <text
                x={clamp(xOf(currentTemp), MARGIN.left + 32, VB_W - MARGIN.right - 32)}
                y={MARGIN.top + 16}
                text-anchor="middle"
                fill="#fbbf24"
                font-size="11"
                font-weight="600"
              >
                {currentTemp.toFixed(1)}°C
              </text>
            </g>
          )}

          <polygon points={areaPoints} fill="url(#curveFill)" />
          <polyline points={linePoints} fill="none" stroke="#38bdf8" stroke-width="2.6" stroke-linejoin="round" stroke-linecap="round" />

          {sorted.map(([t, d], i) => {
            const cx = xOf(t);
            const cy = yOf(d);
            const active = activeIdx === i;
            return (
              <g
                key={i}
                class="curve-handle"
                onPointerDown={(e) => startDrag(i, e)}
                onPointerEnter={() => setHover(i)}
                onPointerLeave={() => setHover(-1)}
                style={{ cursor: 'grab' }}
              >
                <circle cx={cx} cy={cy} r={active ? 15 : 12} fill="rgba(56,189,248,0.14)" />
                <circle cx={cx} cy={cy} r={active ? 7 : 6} fill="#0b1220" stroke="#38bdf8" stroke-width="2.4" />
                <circle cx={cx} cy={cy} r={2.2} fill="#38bdf8" />
                {(active || hover === i) && (
                  <g pointer-events="none">
                    <rect x={clamp(cx - 42, 2, VB_W - 86)} y={clamp(cy - 36, 2, VB_H - 30)} width="84" height="22" rx="6" fill="rgba(8,13,22,0.92)" stroke="rgba(148,163,184,0.28)" />
                    <text x={clamp(cx, 44, VB_W - 44)} y={clamp(cy - 21, 17, VB_H - 15)} text-anchor="middle" fill="#e7eef9" font-size="11">
                      {t.toFixed(1)}°C · {d}%
                    </text>
                  </g>
                )}
              </g>
            );
          })}
        </svg>
      </div>

      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginTop: '10px', marginBottom: '8px' }}>
        <span style={{ fontSize: '11.5px', color: 'var(--muted)' }}>拖动圆点调整曲线，温度与占空比也可直接输入</span>
        <button className="btn sm" onClick={addPoint} disabled={sorted.length >= 10}>
          <Icon name="plus" size={13} /> 添加节点
        </button>
      </div>
      <div className="curve-points">
        {sorted.map(([t, d], i) => (
          <div key={i} className="curve-point">
            <span style={{ color: 'var(--muted)' }}>T</span>
            <input
              type="number"
              step="0.5"
              value={t}
              onInput={(e) => updatePoint(i, 0, e.currentTarget.value)}
              title="触发温度 (°C)"
            />
            <span style={{ color: 'var(--muted)' }}>°C →</span>
            <input
              type="number"
              step="1"
              value={d}
              onInput={(e) => updatePoint(i, 1, e.currentTarget.value)}
              title="风扇占空比 (%)"
            />
            <span style={{ color: 'var(--muted)' }}>%</span>
            <button onClick={() => removePoint(i)} disabled={sorted.length <= 2} title="删除节点">
              ×
            </button>
          </div>
        ))}
      </div>
    </div>
  );
}

function tempSourceKey(src) {
  return src ? `${src.device_uid}|${src.temp_name}` : '';
}

function parseTempSourceKey(key, sources) {
  const s = (sources || []).find((x) => tempSourceKey(x) === key);
  if (!s) return null;
  return { device_uid: s.device_uid, temp_name: s.temp_name };
}

function ownershipLabel(mode) {
  return mode === 'firmware' ? '固件自动' : 'CoolerControl 接管';
}

export function Fan({ notify }) {
  const poll = usePolling(getFanOverview, 2000, []);
  const data = poll.data;
  const [tab, setTab] = useState('auto');
  const [points, setPoints] = useState(() => PRESETS[1].points.map((p) => [...p]));
  const [sourceKey, setSourceKey] = useState('');
  const [manualPwm, setManualPwm] = useState(50);
  const [busy, setBusy] = useState(false);
  const [dirtyCurve, setDirtyCurve] = useState(false);
  const [dirtyManual, setDirtyManual] = useState(false);
  const initedRef = useRef(false);

  useEffect(() => {
    if (!data) return;
    if (!initedRef.current) {
      initedRef.current = true;
    }
    if (!dirtyCurve) {
      setPoints(normalizeCurve(data.curve?.points || PRESETS[1].points));
      const src = data.curve?.temp_source;
      if (src?.device_uid) setSourceKey(tempSourceKey(src));
      else {
        const primary = (data.temp_sources || []).find((s) => s.primary) || (data.temp_sources || [])[0];
        if (primary) setSourceKey(tempSourceKey(primary));
      }
    }
    if (!dirtyManual) {
      setManualPwm(clamp(Math.round(data.manual_pwm || data.channel?.duty || 0), 0, 100));
    }
  }, [data?.ts]);

  const sources = data?.temp_sources || [];
  const selectedSource = sources.find((s) => tempSourceKey(s) === sourceKey) || sources.find((s) => s.primary) || sources[0] || null;
  const currentTemp = selectedSource?.temp ?? null;
  const channel = data?.channel;
  const mode = data?.mode || 'firmware';
  const modeLabel =
    mode === 'auto'
      ? '自动曲线'
      : mode === 'manual'
        ? '手动控制'
        : mode === 'profile'
          ? '其他温控配置'
          : '固件自动';

  const applyControl = async (body, okMsg) => {
    setBusy(true);
    try {
      const res = await controlFan(body);
      setDirtyCurve(false);
      setDirtyManual(false);
      initedRef.current = false;
      notify(okMsg, 'ok');
      poll.refresh();
    } catch (e) {
      notify(`操作失败：${e?.message || e}`, 'err');
    } finally {
      setBusy(false);
    }
  };

  const applyCurve = () => {
    const src = parseTempSourceKey(sourceKey, sources);
    applyControl(
      {
        mode: 'auto',
        curve: normalizeCurve(points),
        temp_source: src,
      },
      '自动曲线已保存并启用'
    );
  };

  const applyManual = () => {
    applyControl({ mode: 'manual', pwm: Math.round(manualPwm) }, `手动占空比已设置为 ${Math.round(manualPwm)}%`);
  };

  const applyFirmware = () => {
    if (!window.confirm('确定恢复固件自动控制？\n\nCoolerControl 会把风扇控制权交还给主板 BIOS，当前曲线或手动占空比将不再生效。')) return;
    applyControl({ mode: 'firmware' }, '已恢复固件自动控制');
  };

  if (poll.error && !data) {
    const needToken = /token/i.test(poll.error);
    return (
      <>
        <div className="error-banner">
          <Icon name="alert" size={16} />
          <span>无法连接 CoolerControl：{poll.error}</span>
        </div>
        {needToken && (
          <div className="note warn">
            首次使用风扇控制前，请在主机终端执行一次 <code>sudo hostdata-setup-fan</code>，输入 CoolerControl 管理员密码以生成 HostData 专用 API 令牌（仅保存令牌，不保存密码）。完成后刷新本页即可。
          </div>
        )}
      </>
    );
  }

  if (!data) {
    return (
      <div className="grid grid-2">
        <div className="card skeleton" style={{ height: '260px' }} />
        <div className="card skeleton" style={{ height: '260px' }} />
      </div>
    );
  }

  const controllable = channel?.controllable !== false;
  const maxDuty = channel?.max_duty || 100;
  const minDuty = channel?.min_duty || 0;

  return (
    <>
      {poll.error && (
        <div className="error-banner">
          <Icon name="alert" size={16} />
          <span>刷新数据失败：{poll.error}（当前显示最近一次有效数据）</span>
        </div>
      )}

      <div className="fan-hero">
        <div className="card fan-visual">
          <FanDial rpm={channel?.rpm} duty={channel?.duty} maxDuty={maxDuty} mode={mode} />
          <div className="fan-info">
            <div style={{ display: 'flex', alignItems: 'center', gap: '10px', flexWrap: 'wrap' }}>
              <h2>CPU 风扇</h2>
              <span className={`pill ${mode === 'auto' ? 'info' : mode === 'manual' ? 'warn' : 'ok'}`}>
                {modeLabel}
              </span>
              <span className="pill">{data.device?.name || 'NCT6793'}</span>
            </div>
            <div style={{ fontSize: '12px', color: 'var(--muted)' }}>
              调速通道 {channel?.name || 'fan2'}（主板 pwm2）· 控制器 {data.device?.system_name || 'nct6793'}
            </div>
            <div className="fan-meta">
              <div className="mini-metric">
                <div className="k">当前温度源</div>
                <div className="v">
                  {selectedSource ? `${tempLabelZh(selectedSource.label)} · ${currentTemp != null ? `${currentTemp.toFixed(1)}°C` : '—'}` : '—'}
                </div>
              </div>
              <div className="mini-metric">
                <div className="k">控制权</div>
                <div className="v">{ownershipLabel(mode)}</div>
              </div>
              <div className="mini-metric">
                <div className="k">可调范围</div>
                <div className="v">
                  {minDuty}% – {maxDuty}%
                </div>
              </div>
              <div className="mini-metric">
                <div className="k">控制状态</div>
                <div className="v" style={{ color: controllable ? 'var(--green)' : 'var(--red)' }}>
                  {controllable ? '可控制' : '只读'}
                </div>
              </div>
            </div>
          </div>
        </div>

        <div className="card card-pad">
          <div style={{ display: 'flex', alignItems: 'center', gap: '10px', marginBottom: '12px' }}>
            <div style={{ fontWeight: 650 }}>当前温度</div>
            <span style={{ fontSize: '11.5px', color: 'var(--muted)' }}>来自 {data.device?.name || 'NCT6793'} 与 CPU/NVMe</span>
          </div>
          <div className="temp-grid" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(140px, 1fr))' }}>
            {(data.temperatures || []).map((t) => (
              <div key={`${t.device_uid}-${t.name}`} className={`temp-chip ${tempTone(t.temp)}`}>
                <div className="t-icon">
                  <Icon name="thermo" size={15} />
                </div>
                <div style={{ minWidth: 0 }}>
                  <div className="t-label" title={`${t.label} · ${t.device}`}>
                    {tempLabelZh(t.label)}
                  </div>
                  <div className="t-val">{t.temp != null ? `${Number(t.temp).toFixed(1)}°C` : '—'}</div>
                </div>
              </div>
            ))}
          </div>
          <div className="note" style={{ marginTop: '12px' }}>
            仅显示已验证的可信温度源；NCT6793D 的 SYSTIN、AUXTIN1/2、TSI 等异常通道已过滤。GPU 温度以 CPU 封装温度近似。
          </div>
        </div>
      </div>

      <div className="card">
        <div className="card-header">
          <h3>控制方式</h3>
          <span className="sub">所有写入通过 CoolerControl 守护进程完成，HostData 不直接操作 PWM</span>
        </div>
        <div className="card-body control-section">
          <div className="mode-tabs">
            <button className={`mode-tab ${tab === 'auto' ? 'active' : ''}`} onClick={() => setTab('auto')}>
              <div className="mt-title">
                <Icon name="shield" size={15} /> 自动曲线
              </div>
              <div className="mt-desc">按温度源自动调节风扇转速，保存后立即生效并持久化</div>
            </button>
            <button className={`mode-tab ${tab === 'manual' ? 'active' : ''}`} onClick={() => setTab('manual')}>
              <div className="mt-title">
                <Icon name="bolt" size={15} /> 手动控制
              </div>
              <div className="mt-desc">固定占空比，适合测试或临时强制散热</div>
            </button>
            <button className={`mode-tab ${tab === 'firmware' ? 'active' : ''}`} onClick={() => setTab('firmware')}>
              <div className="mt-title">
                <Icon name="power" size={15} /> 固件自动
              </div>
              <div className="mt-desc">交还给主板 BIOS 控制，CoolerControl 不再干预</div>
            </button>
          </div>

          {mode === 'profile' && (
            <div className="note warn">
              当前风扇由 CoolerControl 中的其他配置（{data.active_profile_uid || '未知'}）控制。保存下方自动曲线会切换为 HostData 曲线。
            </div>
          )}

          {tab === 'auto' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
              <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', alignItems: 'flex-end' }}>
                <div className="field" style={{ flex: '1 1 260px', maxWidth: '420px' }}>
                  <label>温度源</label>
                  <select
                    className="select"
                    value={sourceKey}
                    onChange={(e) => {
                      setSourceKey(e.currentTarget.value);
                      setDirtyCurve(true);
                    }}
                  >
                    {sources.map((s) => (
                      <option key={tempSourceKey(s)} value={tempSourceKey(s)}>
                        {tempLabelZh(s.label)} · {s.device} · {s.temp != null ? `${s.temp.toFixed(1)}°C` : '—'}
                      </option>
                    ))}
                  </select>
                </div>
                <div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap' }}>
                  {PRESETS.map((p) => (
                    <button
                      key={p.key}
                      className="btn sm"
                      title={p.desc}
                      onClick={() => {
                        setPoints(p.points.map((x) => [...x]));
                        setDirtyCurve(true);
                      }}
                    >
                      {p.label}
                    </button>
                  ))}
                </div>
              </div>

              <CurveEditor
                points={points}
                currentTemp={currentTemp}
                onChange={(next) => {
                  setPoints(next);
                  setDirtyCurve(true);
                }}
              />

              <div style={{ display: 'flex', alignItems: 'center', gap: '10px', flexWrap: 'wrap' }}>
                <button className="btn primary" onClick={applyCurve} disabled={busy || !controllable}>
                  <Icon name="save" size={15} /> 保存并启用自动曲线
                </button>
                <span style={{ fontSize: '11.5px', color: 'var(--muted)' }}>
                  当前曲线：{data.curve?.exists ? data.curve.name : '尚未创建，将创建 HostData 自动曲线'}
                </span>
              </div>
            </div>
          )}

          {tab === 'manual' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
              <div className="slider-row">
                <span style={{ fontSize: '12px', color: 'var(--muted)', width: '46px' }}>占空比</span>
                <input
                  className="slider"
                  type="range"
                  min={minDuty}
                  max={maxDuty}
                  step="1"
                  value={manualPwm}
                  style={{ '--pct': `${manualPwm}%` }}
                  onInput={(e) => {
                    setManualPwm(Number(e.currentTarget.value));
                    setDirtyManual(true);
                  }}
                />
                <span className="num" style={{ fontSize: '20px', fontWeight: 720, width: '58px', textAlign: 'right' }}>
                  {Math.round(manualPwm)}%
                </span>
              </div>
              <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
                {[
                  { label: '静音 20%', v: 20 },
                  { label: '标准 50%', v: 50 },
                  { label: '强冷 80%', v: 80 },
                  { label: '全速 100%', v: 100 },
                ].map((b) => (
                  <button
                    key={b.v}
                    className="btn sm"
                    onClick={() => {
                      setManualPwm(clamp(b.v, minDuty, maxDuty));
                      setDirtyManual(true);
                    }}
                  >
                    {b.label}
                  </button>
                ))}
              </div>
              <div style={{ display: 'flex', alignItems: 'center', gap: '10px', flexWrap: 'wrap' }}>
                <button className="btn primary" onClick={applyManual} disabled={busy || !controllable}>
                  <Icon name="save" size={15} /> 应用手动占空比
                </button>
                <span style={{ fontSize: '11.5px', color: 'var(--muted)' }}>
                  手动模式会持续写入固定占空比，直到切换到自动曲线或恢复固件自动
                </span>
              </div>
            </div>
          )}

          {tab === 'firmware' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
              <div className="note warn">
                恢复固件自动会把 PWM 控制权交还给主板 BIOS（恢复 pwm2_enable 的默认/自动模式）。当前 {channel?.rpm ?? 0} RPM，
                {mode === 'firmware' ? '由主板 BIOS 自动控制。' : `占空比 ${Number(channel?.duty || 0).toFixed(0)}%。`}
              </div>
              <div>
                <button className="btn danger" onClick={applyFirmware} disabled={busy || !controllable}>
                  <Icon name="power" size={15} /> 恢复固件自动控制
                </button>
              </div>
            </div>
          )}
        </div>
      </div>
    </>
  );
}
