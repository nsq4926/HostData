import { useMemo, useState } from 'preact/hooks';
import { getFanOverview, getHostData } from '../api.js';
import { usePolling } from '../hooks.js';
import { TimeChart } from '../components/Chart.jsx';
import { Ring } from '../components/Ring.jsx';
import { Icon } from '../icons.jsx';
import {
  allDimsExcept,
  extract,
  lastValue,
  latest,
  seriesOf,
  sumDims,
} from '../data.js';
import {
  PALETTE,
  fmtBytes,
  fmtGpuFreq,
  fmtNumber,
  fmtUnits,
  fmtUptime,
  pctTone,
  serviceStateLabel,
  tempTone,
} from '../format.js';

const RANGES = [
  { key: '5m', label: '5 分钟', window: 300, points: 60 },
  { key: '15m', label: '15 分钟', window: 900, points: 90 },
  { key: '1h', label: '1 小时', window: 3600, points: 120 },
  { key: '6h', label: '6 小时', window: 21600, points: 120 },
];

function lastPt(points) {
  for (let i = points.length - 1; i >= 0; i--) {
    const v = points[i][1];
    if (v != null && Number.isFinite(Number(v))) return Number(v);
  }
  return null;
}

function chartMeta(catalog, key) {
  return catalog?.groups?.find((g) => g.key === key)?.charts || [];
}

function buildChartIDs(catalog) {
  if (!catalog) return [];
  const ids = [];
  const seen = new Set();
  const add = (id) => {
    if (id && !seen.has(id)) {
      seen.add(id);
      ids.push(id);
    }
  };
  const addGroup = (key, filter) => {
    for (const c of chartMeta(catalog, key)) {
      if (!filter || filter(c)) add(c.id);
    }
  };
  // Core first so the 60-chart cap never drops the essentials.
  addGroup('system');
  addGroup('temperatures');
  addGroup('fans');
  addGroup('network');
  addGroup('disk_io');
  addGroup('disk_space');
  addGroup('gpu');
  addGroup('nvme');
  addGroup('services');
  return ids;
}

function StatCard({ icon, label, tag, value, unit, desc, ring, color = '#38bdf8', onClick }) {
  return (
    <div className="card stat-card" onClick={onClick} style={onClick ? { cursor: 'pointer' } : undefined}>
      <div className="stat-main">
        <div className="stat-label">
          <Icon name={icon} size={14} />
          <span>{label}</span>
          {tag && <span className="tag">{tag}</span>}
        </div>
        <div className="stat-value">
          {value}
          {unit && <span className="unit">{unit}</span>}
        </div>
        <div className="stat-desc">{desc}</div>
      </div>
      {ring != null && (
        <Ring value={ring} color={color} size={74} stroke={7}>
          <span>{Math.round(ring)}%</span>
        </Ring>
      )}
    </div>
  );
}

function InfoRow({ k, v }) {
  return (
    <div style={{ display: 'flex', justifyContent: 'space-between', gap: '12px', padding: '7px 0', borderBottom: '1px solid rgba(148,163,184,0.07)' }}>
      <span style={{ color: 'var(--muted)', fontSize: '12px' }}>{k}</span>
      <span style={{ fontWeight: 600, fontSize: '12.5px', textAlign: 'right', wordBreak: 'break-word' }}>{v}</span>
    </div>
  );
}

export function Overview({ catalog, theme, navigate }) {
  const [range, setRange] = useState(RANGES[0]);
  const chartIDs = useMemo(() => buildChartIDs(catalog), [catalog]);
  const chartKey = chartIDs.join(',');
  const hostData = usePolling(() => getHostData(chartIDs, range.window, range.points), 2500, [chartKey, range.window]);
  const fanPoll = usePolling(getFanOverview, 3000, []);
  const data = hostData.data;
  const fan = fanPoll.data;

  const S = (id) => seriesOf(data, id);
  const core = (id) => {
    const s = S(id);
    if (!s) return null;
    const dims = allDimsExcept(s);
    return latest(s, dims[0]);
  };

  // CPU
  const cpuS = S('system.cpu');
  const cpuDims = allDimsExcept(cpuS);
  const cpuPts = sumDims(cpuS, cpuDims);
  const cpuNow = lastPt(cpuPts) ?? 0;
  const iowaitPts = extract(cpuS, 'iowait');

  // Memory
  const ramS = S('system.ram');
  const ramUsed = latest(ramS, 'used') || 0;
  const ramCached = latest(ramS, 'cached') || 0;
  const ramFree = latest(ramS, 'free') || 0;
  const ramBuffers = latest(ramS, 'buffers') || 0;
  const ramTotal = ramUsed + ramCached + ramFree + ramBuffers;
  const memPct = ramTotal > 0 ? (ramUsed / ramTotal) * 100 : 0;

  // Load / uptime / pressure
  const loadS = S('system.load');
  const load1 = latest(loadS, 'load1');
  const load5 = latest(loadS, 'load5');
  const load15 = latest(loadS, 'load15');
  const uptime = latest(S('system.uptime'), 'uptime');
  const cpuPressS = S('system.cpu_some_pressure');
  const cpuPress = latest(cpuPressS, 'some 60') ?? core('system.cpu_some_pressure');
  const memPressS = S('system.memory_some_pressure');
  const memPress = latest(memPressS, 'some 60') ?? core('system.memory_some_pressure');

  // Temperatures
  const temps = chartMeta(catalog, 'temperatures').map((c) => {
    const s = S(c.id);
    const v = latest(s, 'input') ?? (s ? latest(s, allDimsExcept(s)[0]) : null);
    return { id: c.id, label: c.label, units: c.units, value: v };
  });
  const validTemps = temps.filter((t) => t.value != null);
  const maxTemp = validTemps.length ? validTemps.reduce((a, b) => (a.value >= b.value ? a : b)) : null;
  const cpuTemp = temps.find((t) => t.label === 'CPU 封装') || validTemps[0];
  const tempSeriesDefs = ['CPU 封装', '主板 CPU 温度', 'NVMe 温度', 'PCH 温度'];
  const tempChartSeries = tempSeriesDefs
    .map((label, i) => {
      const t = temps.find((x) => x.label === label);
      if (!t) return null;
      return {
        label,
        points: extract(S(t.id), 'input'),
        color: PALETTE[i % PALETTE.length],
      };
    })
    .filter(Boolean);

  // Fan
  const fanCharts = chartMeta(catalog, 'fans');
  const fanChart = fanCharts[0];
  const fanRpmNetdata = fanChart ? latest(S(fanChart.id), 'input') : null;
  const fanRpm = fan?.channel?.rpm ?? fanRpmNetdata ?? 0;
  const fanDuty = fan?.channel?.duty;
  const fanModeLabel = !fan
    ? '未连接'
    : fan.mode === 'auto'
      ? '自动曲线'
      : fan.mode === 'manual'
        ? '手动控制'
        : fan.mode === 'profile'
          ? '其他温控配置'
          : '固件自动';

  // GPU
  const gpuCharts = chartMeta(catalog, 'gpu');
  const gpuS = (label) => {
    const c = gpuCharts.find((x) => x.label === label);
    return c ? S(c.id) : null;
  };
  const gpuEngine = (label) => {
    const s = gpuS(label);
    return s ? latest(s, 'busy') : null;
  };
  const gpuChartSeries = [
    ['3D 渲染', '#38bdf8'],
    ['视频引擎', '#2dd4bf'],
    ['视频增强', '#818cf8'],
    ['Blitter 引擎', '#a78bfa'],
  ]
    .map(([label, color]) => {
      const s = gpuS(label);
      return s ? { label, color, points: extract(s, 'busy') } : null;
    })
    .filter(Boolean);
  const gpuRender = gpuEngine('3D 渲染');
  const gpuVideo = gpuEngine('视频引擎');
  const gpuVideoEnh = gpuEngine('视频增强');
  const gpuBlit = gpuEngine('Blitter 引擎');
  const gpuFreqS = gpuS('GPU 频率');
  const gpuFreq = gpuFreqS ? latest(gpuFreqS, 'frequency') : null;
  const gpuPowerS = gpuS('GPU 功耗');
  const gpuPower = gpuPowerS ? (latest(gpuPowerS, 'gpu') ?? latest(gpuPowerS, 'package')) : null;

  // NVMe / storage
  const nvmeS = (label) => {
    const c = chartMeta(catalog, 'nvme').find((x) => x.label === label);
    return c ? S(c.id) : null;
  };
  const nvmeTempS = nvmeS('NVMe 温度');
  const nvmeTemp = latest(nvmeTempS, 'temperature') ?? temps.find((t) => t.label === 'NVMe 温度')?.value;
  const nvmeSpare = latest(nvmeS('可用备用空间'), 'spare');
  const nvmeEndurance = latest(nvmeS('预计寿命已用'), 'used');
  const nvmeMedia = latest(nvmeS('介质错误'), 'media');
  const nvmeUnsafe = latest(nvmeS('异常断电次数'), 'unsafe');
  const nvmePowerOn = latest(nvmeS('通电时间'), 'power-on');
  const nvmeCycles = latest(nvmeS('通电次数'), 'power');
  const nvmeIoS = nvmeS('累计读写量');
  const nvmeReadRaw = latest(nvmeIoS, 'read');
  const nvmeWrittenRaw = latest(nvmeIoS, 'written');
  const nvmeRead = nvmeReadRaw != null ? Math.abs(nvmeReadRaw) : null;
  const nvmeWritten = nvmeWrittenRaw != null ? Math.abs(nvmeWrittenRaw) : null;
  const rootS = S('disk_space./');
  const rootUsed = latest(rootS, 'used') || 0;
  const rootAvail = latest(rootS, 'avail') || 0;
  const rootReserved = latest(rootS, 'reserved_for_root') || 0;
  const rootTotal = rootUsed + rootAvail + rootReserved;
  const rootPct = rootTotal > 0 ? (rootUsed / rootTotal) * 100 : 0;

  // Network
  const netCharts = chartMeta(catalog, 'network');
  const netChart = netCharts.find((c) => c.id === 'net.enp2s0') || netCharts[0];
  const netS = netChart ? S(netChart.id) : null;
  const netRx = latest(netS, 'received');
  const netTxRaw = latest(netS, 'sent');
  const netTx = netTxRaw != null ? Math.abs(netTxRaw) : null;
  const netSeries = netS
    ? [
        { label: '接收', points: extract(netS, 'received').map(([t, v]) => [t, v == null ? null : Math.abs(v) / 1000]), color: PALETTE[0] },
        { label: '发送', points: extract(netS, 'sent').map(([t, v]) => [t, v == null ? null : Math.abs(v) / 1000]), color: PALETTE[1] },
      ]
    : [];

  // Disk IO
  const diskCharts = chartMeta(catalog, 'disk_io');
  const diskChart = diskCharts.find((c) => c.id.startsWith('disk.') && c.id.includes('nvme')) || diskCharts.find((c) => c.id.startsWith('disk.'));
  const diskS = diskChart ? S(diskChart.id) : null;
  const diskRead = latest(diskS, 'reads');
  const diskWriteRaw = latest(diskS, 'writes');
  const diskWrite = diskWriteRaw != null ? Math.abs(diskWriteRaw) : null;
  const diskUtilChart = diskCharts.find((c) => c.id.startsWith('disk_util.'));
  const diskUtil = diskUtilChart ? latest(S(diskUtilChart.id), 'utilization') : null;
  const diskSeries = diskS
    ? [
        { label: '读取', points: extract(diskS, 'reads').map(([t, v]) => [t, v == null ? null : Math.abs(v) / 1024]), color: PALETTE[0] },
        { label: '写入', points: extract(diskS, 'writes').map(([t, v]) => [t, v == null ? null : Math.abs(v) / 1024]), color: PALETTE[3] },
      ]
    : [];

  // Memory chart
  const memSeries = ramS
    ? [
        { label: '已用', points: extract(ramS, 'used').map(([t, v]) => [t, v == null ? null : v / 1024]), color: PALETTE[0] },
        { label: '缓存', points: extract(ramS, 'cached').map(([t, v]) => [t, v == null ? null : v / 1024]), color: PALETTE[2] },
        { label: '空闲', points: extract(ramS, 'free').map(([t, v]) => [t, v == null ? null : v / 1024]), color: PALETTE[1] },
      ]
    : [];

  // Services
  const services = chartMeta(catalog, 'services').map((c) => {
    const s = S(c.id);
    let state = 'inactive';
    for (const st of ['failed', 'active', 'activating', 'deactivating']) {
      if (latest(s, st) > 0.5) {
        state = st;
        break;
      }
    }
    return { id: c.id, label: c.label, state };
  });

  const host = catalog?.host;
  const rangeControl = (
    <div className="segmented">
      {RANGES.map((r) => (
        <button key={r.key} className={range.key === r.key ? 'active' : ''} onClick={() => setRange(r)}>
          {r.label}
        </button>
      ))}
    </div>
  );

  return (
    <>
      {hostData.error && !data && (
        <div className="error-banner">
          <Icon name="alert" size={16} />
          <span>无法获取监控数据：{hostData.error}</span>
        </div>
      )}

      <div className="grid grid-4">
        <StatCard
          icon="cpu"
          label="CPU 使用率"
          tag={`${host?.cores_total || 12} 线程`}
          value={cpuNow.toFixed(1)}
          unit="%"
          desc={
            <>
              负载 <strong>{load1 != null ? load1.toFixed(2) : '—'}</strong> · 温度{' '}
              <strong>{cpuTemp?.value != null ? `${cpuTemp.value.toFixed(1)}°C` : '—'}</strong>
            </>
          }
          ring={cpuNow}
          color={cpuNow > 85 ? '#fb7185' : '#38bdf8'}
        />
        <StatCard
          icon="memory"
          label="内存使用"
          tag="物理内存"
          value={memPct.toFixed(1)}
          unit="%"
          desc={
            <>
              已用 <strong>{fmtBytes(ramUsed * 1024 * 1024)}</strong> / {fmtBytes(ramTotal * 1024 * 1024)}
            </>
          }
          ring={memPct}
          color="#2dd4bf"
        />
        <StatCard
          icon="thermo"
          label="最高温度"
          tag={maxTemp?.label || '传感器'}
          value={maxTemp ? maxTemp.value.toFixed(1) : '—'}
          unit="°C"
          desc={
            <>
              CPU 封装 <strong>{cpuTemp?.value != null ? `${cpuTemp.value.toFixed(1)}°C` : '—'}</strong> · 共 {validTemps.length} 个传感器
            </>
          }
          ring={maxTemp ? Math.min(100, (maxTemp.value / 100) * 100) : 0}
          color={maxTemp && maxTemp.value >= 80 ? '#fb7185' : maxTemp && maxTemp.value >= 65 ? '#fbbf24' : '#a78bfa'}
        />
        <StatCard
          icon="fan"
          label="CPU 风扇"
          tag={fanModeLabel}
          value={Math.round(fanRpm)}
          unit="RPM"
          desc={
            fan?.mode === 'firmware' ? (
              <>由主板 BIOS 自动控制 · 点击进入风扇控制 →</>
            ) : (
              <>
                占空比 <strong>{fanDuty != null ? `${Number(fanDuty).toFixed(0)}%` : '—'}</strong> · 点击进入风扇控制 →
              </>
            )
          }
          onClick={() => navigate('/fan')}
        />
      </div>

      <div className="grid grid-3">
        <div className="card span-2">
          <div className="card-header">
            <h3>CPU 使用率</h3>
            <span className="sub">最近 {range.label}</span>
            <div className="spacer" />
            {rangeControl}
          </div>
          <div className="card-body">
            <TimeChart
              theme={theme}
              height={220}
              minY={0}
              maxY={100}
              yFormat={(v) => `${Math.round(v)}%`}
              series={[
                { label: '总使用率', points: cpuPts, color: '#38bdf8' },
                { label: 'I/O 等待', points: iowaitPts, color: '#fbbf24' },
              ]}
            />
          </div>
        </div>
        <div className="card">
          <div className="card-header">
            <h3>系统状态</h3>
            <span className="sub">主机概览</span>
          </div>
          <div className="card-body" style={{ paddingTop: '10px' }}>
            <InfoRow k="主机名" v={host?.hostname || '—'} />
            <InfoRow k="系统" v={`${host?.os_name || '—'} ${host?.os_version || ''}`} />
            <InfoRow k="内核" v={host?.kernel_version || '—'} />
            <InfoRow k="运行时间" v={fmtUptime(uptime)} />
            <InfoRow k="平均负载" v={`${load1 != null ? load1.toFixed(2) : '—'} / ${load5 != null ? load5.toFixed(2) : '—'} / ${load15 != null ? load15.toFixed(2) : '—'}`} />
            <InfoRow k="CPU 压力 (60s)" v={cpuPress != null ? `${cpuPress.toFixed(1)}%` : '—'} />
            <InfoRow k="内存压力 (60s)" v={memPress != null ? `${memPress.toFixed(1)}%` : '—'} />
            <InfoRow k="Netdata 版本" v={host?.version || '—'} />
          </div>
        </div>
      </div>

      <div className="grid grid-3">
        <div className="card">
          <div className="card-header">
            <h3>内存</h3>
            <span className="sub">已用 / 缓存 / 空闲 (GiB)</span>
          </div>
          <div className="card-body">
            <TimeChart
              theme={theme}
              height={180}
              minY={0}
              yFormat={(v) => `${v.toFixed(1)}G`}
              series={memSeries}
            />
          </div>
        </div>
        <div className="card">
          <div className="card-header">
            <h3>网络吞吐</h3>
            <span className="sub">{netChart ? netChart.label : '网络'} · Mbps</span>
            <div className="spacer" />
            <span className="pill info">
              ↓ {netRx != null ? fmtUnits(netRx, 'kilobits/s') : '—'} · ↑ {netTx != null ? fmtUnits(netTx, 'kilobits/s') : '—'}
            </span>
          </div>
          <div className="card-body">
            <TimeChart
              theme={theme}
              height={180}
              minY={0}
              yFormat={(v) => `${v.toFixed(1)}M`}
              series={netSeries}
            />
          </div>
        </div>
        <div className="card">
          <div className="card-header">
            <h3>磁盘 I/O</h3>
            <span className="sub">NVMe · MiB/s</span>
            <div className="spacer" />
            <span className="pill">
              读 {diskRead != null ? fmtUnits(diskRead, 'KiB/s') : '—'} · 写 {diskWrite != null ? fmtUnits(diskWrite, 'KiB/s') : '—'}
            </span>
          </div>
          <div className="card-body">
            <TimeChart
              theme={theme}
              height={180}
              minY={0}
              yFormat={(v) => `${v.toFixed(1)}M`}
              series={diskSeries}
            />
          </div>
        </div>
      </div>

      <div className="grid grid-3">
        <div className="card span-2">
          <div className="card-header">
            <h3>温度趋势</h3>
            <span className="sub">最近 {range.label} · 仅显示可信传感器</span>
          </div>
          <div className="card-body">
            <TimeChart
              theme={theme}
              height={400}
              yFormat={(v) => `${Math.round(v)}°`}
              series={tempChartSeries}
            />
          </div>
        </div>
        <div className="card">
          <div className="card-header">
            <h3>温度传感器</h3>
            <span className="sub">{validTemps.length} 个</span>
          </div>
          <div className="card-body">
            <div className="temp-grid" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(138px, 1fr))' }}>
              {temps.slice(0, 12).map((t) => (
                <div key={t.id} className={`temp-chip ${tempTone(t.value)}`}>
                  <div className="t-icon">
                    <Icon name="thermo" size={15} />
                  </div>
                  <div style={{ minWidth: 0 }}>
                    <div className="t-label" title={t.label}>
                      {t.label}
                    </div>
                    <div className="t-val">{t.value != null ? `${t.value.toFixed(1)}°C` : '—'}</div>
                  </div>
                </div>
              ))}
            </div>
            {temps.length > 12 && (
              <div style={{ marginTop: '10px', fontSize: '11.5px', color: 'var(--muted)' }}>
                其余 {temps.length - 12} 个传感器见“硬件与存储”页面
              </div>
            )}
          </div>
        </div>
      </div>

      <div className="grid grid-3">
        <div className="card">
          <div className="card-header">
            <h3>Intel 核显</h3>
            <span className="sub">UHD 630</span>
            <div className="spacer" />
            <span className="pill purple">
              {gpuFreq != null ? fmtGpuFreq(gpuFreq) : '—'}
            </span>
          </div>
          <div className="card-body" style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
            {[
              { label: '3D 渲染', v: gpuRender, color: '#38bdf8' },
              { label: '视频引擎', v: gpuVideo, color: '#2dd4bf' },
              { label: '视频增强', v: gpuVideoEnh, color: '#818cf8' },
              { label: 'Blitter 引擎', v: gpuBlit, color: '#a78bfa' },
            ].map((e) => (
              <div key={e.label}>
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '12px', marginBottom: '5px' }}>
                  <span style={{ color: 'var(--muted)' }}>{e.label}</span>
                  <span className="num" style={{ fontWeight: 650 }}>
                    {e.v != null ? `${e.v.toFixed(1)}%` : '—'}
                  </span>
                </div>
                <div className="meter">
                  <span style={{ width: `${Math.max(0, Math.min(100, e.v || 0))}%`, background: e.color }} />
                </div>
              </div>
            ))}
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '12px', color: 'var(--muted)', marginTop: '2px' }}>
              <span>GPU 功耗</span>
              <strong style={{ color: 'var(--text)' }}>{gpuPower != null ? fmtUnits(gpuPower, 'Watts') : '—'}</strong>
            </div>
            <div style={{ marginTop: '4px' }}>
              <TimeChart
                theme={theme}
                height={130}
                minY={0}
                maxY={100}
                yFormat={(v) => `${Math.round(v)}%`}
                series={gpuChartSeries}
              />
            </div>
          </div>
        </div>

        <div className="card">
          <div className="card-header">
            <h3>NVMe 与存储</h3>
            <span className="sub">512GB NVMe</span>
          </div>
          <div className="card-body" style={{ paddingTop: '10px' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: '14px', marginBottom: '12px' }}>
              <Ring value={rootPct} size={66} stroke={7} color={rootPct > 85 ? '#fb7185' : '#2dd4bf'}>
                <span style={{ fontSize: '13px' }}>{rootPct.toFixed(0)}%</span>
              </Ring>
              <div>
                <div style={{ fontSize: '12px', color: 'var(--muted)' }}>根分区 /</div>
                <div style={{ fontSize: '18px', fontWeight: 700 }}>{fmtBytes(rootUsed * 1024 * 1024 * 1024)}</div>
                <div style={{ fontSize: '11.5px', color: 'var(--muted)' }}>共 {fmtBytes(rootTotal * 1024 * 1024 * 1024)}</div>
              </div>
            </div>
            <InfoRow k="NVMe 温度" v={nvmeTemp != null ? `${nvmeTemp.toFixed(1)}°C` : '—'} />
            <InfoRow k="可用备用空间" v={nvmeSpare != null ? `${nvmeSpare.toFixed(1)}%` : '—'} />
            <InfoRow k="预计寿命已用" v={nvmeEndurance != null ? `${nvmeEndurance.toFixed(1)}%` : '—'} />
            <InfoRow k="介质错误" v={nvmeMedia != null ? fmtNumber(nvmeMedia, 3) : '—'} />
            <InfoRow k="异常断电" v={nvmeUnsafe != null ? `${Math.round(nvmeUnsafe)} 次` : '—'} />
            <InfoRow k="通电时间" v={nvmePowerOn != null ? fmtUnits(nvmePowerOn, 'seconds') : '—'} />
            <InfoRow k="通电次数" v={nvmeCycles != null ? `${Math.round(nvmeCycles)} 次` : '—'} />
            <InfoRow k="累计读取" v={nvmeRead != null ? fmtBytes(nvmeRead) : '—'} />
            <InfoRow k="累计写入" v={nvmeWritten != null ? fmtBytes(nvmeWritten) : '—'} />
          </div>
        </div>

        <div className="card">
          <div className="card-header">
            <h3>关键服务</h3>
            <span className="sub">{services.length} 个</span>
          </div>
          <div className="card-body" style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
            {services.length === 0 && <div className="empty" style={{ padding: '18px' }}>暂无服务状态</div>}
            {services.map((s) => (
              <div key={s.id} className="svc-item" style={{ padding: '9px 11px' }}>
                <span className={`dot ${s.state}`} />
                <span className="name">{s.label}</span>
                <span className="state">{serviceStateLabel(s.state)}</span>
              </div>
            ))}
          </div>
        </div>
      </div>
    </>
  );
}
