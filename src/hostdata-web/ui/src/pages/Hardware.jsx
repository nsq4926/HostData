import { useMemo } from 'preact/hooks';
import { getHostData } from '../api.js';
import { usePolling } from '../hooks.js';
import { TimeChart } from '../components/Chart.jsx';
import { Icon } from '../icons.jsx';
import { allDimsExcept, extract, latest, seriesOf } from '../data.js';
import { PALETTE, fmtGpuFreq, fmtNumber, fmtUnits, tempTone } from '../format.js';

function groupCharts(catalog, key) {
  return catalog?.groups?.find((g) => g.key === key)?.charts || [];
}

function avgLatest(series) {
  if (!series) return null;
  const dims = allDimsExcept(series);
  let sum = 0;
  let n = 0;
  for (const d of dims) {
    const v = latest(series, d);
    if (v != null) {
      sum += v;
      n++;
    }
  }
  return n ? sum / n : null;
}

function sumLatest(series) {
  if (!series) return null;
  const dims = allDimsExcept(series);
  let sum = 0;
  let n = 0;
  for (const d of dims) {
    const v = latest(series, d);
    if (v != null) {
      sum += v;
      n++;
    }
  }
  return n ? sum : null;
}

export function Hardware({ catalog, theme }) {
  const ids = useMemo(() => {
    const out = [];
    for (const key of ['temperatures', 'fans', 'gpu', 'nvme', 'disk_io', 'disk_space', 'cpu_extra']) {
      for (const c of groupCharts(catalog, key)) out.push(c.id);
    }
    return out;
  }, [catalog]);
  const poll = usePolling(() => getHostData(ids, 300, 90), 3000, [ids.join(',')]);
  const data = poll.data;
  const S = (id) => seriesOf(data, id);

  const temps = groupCharts(catalog, 'temperatures').map((c) => {
    const s = S(c.id);
    const v = latest(s, 'input') ?? (s ? latest(s, allDimsExcept(s)[0]) : null);
    return { id: c.id, label: c.label, units: c.units, value: v };
  });
  const validTemps = temps.filter((t) => t.value != null);
  const trendLabels = ['CPU 封装', '主板 CPU 温度', 'NVMe 温度', 'PCH 温度', 'Wi-Fi 温度', '主板 ACPI'];
  const tempSeries = trendLabels
    .map((label, i) => {
      const t = temps.find((x) => x.label === label);
      if (!t) return null;
      return { label, points: extract(S(t.id), 'input'), color: PALETTE[i % PALETTE.length] };
    })
    .filter(Boolean);

  // CPU extras
  const freqAvg = avgLatest(S('cpu.cpufreq'));
  const raplS = S('cpu.powercap_intel_rapl_zone_package-0');
  const raplPower = latest(raplS, 'power') ?? (raplS ? latest(raplS, allDimsExcept(raplS)[0]) : null);
  const throttle = sumLatest(S('cpu.core_throttling'));

  // GPU
  const gpuCharts = groupCharts(catalog, 'gpu');
  const gpuSeries = (label) => {
    const c = gpuCharts.find((x) => x.label === label);
    return c ? S(c.id) : null;
  };
  const engines = [
    { label: '3D 渲染', s: gpuSeries('3D 渲染'), color: '#38bdf8' },
    { label: '视频引擎', s: gpuSeries('视频引擎'), color: '#2dd4bf' },
    { label: '视频增强', s: gpuSeries('视频增强'), color: '#818cf8' },
    { label: 'Blitter 引擎', s: gpuSeries('Blitter 引擎'), color: '#a78bfa' },
  ].map((e) => ({ ...e, value: e.s ? latest(e.s, 'busy') : null }));
  const gpuFreqS = gpuSeries('GPU 频率');
  const gpuFreq = gpuFreqS ? latest(gpuFreqS, 'frequency') : null;
  const gpuPowerS = gpuSeries('GPU 功耗');
  const gpuPower = gpuPowerS ? (latest(gpuPowerS, 'gpu') ?? latest(gpuPowerS, 'package')) : null;
  const gpuChartSeries = engines
    .filter((e) => e.s)
    .map((e) => ({ label: e.label, points: extract(e.s, 'busy'), color: e.color }));

  // NVMe
  const nvmeSeries = (label) => {
    const c = groupCharts(catalog, 'nvme').find((x) => x.label === label);
    return c ? S(c.id) : null;
  };
  const nvmeTempS = nvmeSeries('NVMe 温度');
  const nvmeTemp = latest(nvmeTempS, 'temperature');
  const nvmeSpare = latest(nvmeSeries('可用备用空间'), 'spare');
  const nvmeEndurance = latest(nvmeSeries('预计寿命已用'), 'used');
  const nvmeMedia = latest(nvmeSeries('介质错误'), 'media');
  const nvmeUnsafe = latest(nvmeSeries('异常断电次数'), 'unsafe');
  const nvmePowerOn = latest(nvmeSeries('通电时间'), 'power-on');
  const nvmeCycles = latest(nvmeSeries('通电次数'), 'power');
  const nvmeTempChart = nvmeTempS
    ? [{ label: 'NVMe 温度', points: extract(nvmeTempS, 'temperature'), color: '#fbbf24' }]
    : [];

  // Disk space
  const spaces = groupCharts(catalog, 'disk_space').map((c) => {
    const s = S(c.id);
    const used = latest(s, 'used') || 0;
    const avail = latest(s, 'avail') || 0;
    const reserved = latest(s, 'reserved_for_root') || 0;
    const total = used + avail + reserved;
    return { id: c.id, label: c.label, used, avail, total, pct: total > 0 ? (used / total) * 100 : 0 };
  });

  // Disk IO
  const diskCharts = groupCharts(catalog, 'disk_io');
  const diskS = S(diskCharts.find((c) => c.id.startsWith('disk.') && c.id.includes('nvme'))?.id);
  const diskOpsS = S(diskCharts.find((c) => c.id.startsWith('disk_ops.'))?.id);
  const diskUtilS = S(diskCharts.find((c) => c.id.startsWith('disk_util.'))?.id);
  const diskAwaitS = S(diskCharts.find((c) => c.id.startsWith('disk_await.'))?.id);
  const diskRead = latest(diskS, 'reads');
  const diskWriteRaw = latest(diskS, 'writes');
  const diskWrite = diskWriteRaw != null ? Math.abs(diskWriteRaw) : null;
  const diskReadOps = latest(diskOpsS, 'reads');
  const diskWriteOpsRaw = latest(diskOpsS, 'writes');
  const diskWriteOps = diskWriteOpsRaw != null ? Math.abs(diskWriteOpsRaw) : null;
  const diskUtil = latest(diskUtilS, 'utilization');
  const diskAwait = Math.max(latest(diskAwaitS, 'reads') || 0, latest(diskAwaitS, 'writes') || 0);
  const diskChartSeries = diskS
    ? [
        { label: '读取', points: extract(diskS, 'reads').map(([t, v]) => [t, v == null ? null : Math.abs(v) / 1024]), color: PALETTE[0] },
        { label: '写入', points: extract(diskS, 'writes').map(([t, v]) => [t, v == null ? null : Math.abs(v) / 1024]), color: PALETTE[3] },
      ]
    : [];

  return (
    <>
      {poll.error && !data && (
        <div className="error-banner">
          <Icon name="alert" size={16} />
          <span>无法获取硬件数据：{poll.error}</span>
        </div>
      )}

      <div className="grid grid-4">
        <div className="card stat-card" style={{ minHeight: '106px' }}>
          <div className="stat-main">
            <div className="stat-label">
              <Icon name="thermo" size={14} />
              <span>可信温度传感器</span>
            </div>
            <div className="stat-value">{validTemps.length}<span className="unit">个</span></div>
            <div className="stat-desc">最高 {validTemps.length ? `${Math.max(...validTemps.map((t) => t.value)).toFixed(1)}°C` : '—'}</div>
          </div>
        </div>
        <div className="card stat-card" style={{ minHeight: '106px' }}>
          <div className="stat-main">
            <div className="stat-label">
              <Icon name="cpu" size={14} />
              <span>CPU 平均频率</span>
            </div>
            <div className="stat-value">{freqAvg != null ? fmtUnits(freqAvg, 'MHz') : '—'}</div>
            <div className="stat-desc">封装功耗 {raplPower != null ? fmtUnits(raplPower, 'Watts') : '—'}</div>
          </div>
        </div>
        <div className="card stat-card" style={{ minHeight: '106px' }}>
          <div className="stat-main">
            <div className="stat-label">
              <Icon name="gpu" size={14} />
              <span>Intel 核显</span>
            </div>
            <div className="stat-value">{engines[0].value != null ? `${engines[0].value.toFixed(1)}%` : '—'}</div>
            <div className="stat-desc">3D 负载 · {gpuFreq != null ? fmtGpuFreq(gpuFreq) : '—'} · {gpuPower != null ? fmtUnits(gpuPower, 'Watts') : '—'}</div>
          </div>
        </div>
        <div className="card stat-card" style={{ minHeight: '106px' }}>
          <div className="stat-main">
            <div className="stat-label">
              <Icon name="disk" size={14} />
              <span>NVMe 温度</span>
            </div>
            <div className="stat-value">{nvmeTemp != null ? nvmeTemp.toFixed(1) : '—'}<span className="unit">°C</span></div>
            <div className="stat-desc">寿命已用 {nvmeEndurance != null ? `${nvmeEndurance.toFixed(1)}%` : '—'} · 备用 {nvmeSpare != null ? `${nvmeSpare.toFixed(1)}%` : '—'}</div>
          </div>
        </div>
      </div>

      <div className="card">
        <div className="card-header">
          <h3>温度传感器</h3>
          <span className="sub">NCT6793D 假通道已过滤 · 每 3 秒刷新</span>
        </div>
        <div className="card-body">
          <div className="temp-grid">
            {temps.map((t) => (
              <div key={t.id} className={`temp-chip ${tempTone(t.value)}`}>
                <div className="t-icon">
                  <Icon name="thermo" size={15} />
                </div>
                <div style={{ minWidth: 0 }}>
                  <div className="t-label" title={t.id}>
                    {t.label}
                  </div>
                  <div className="t-val">{t.value != null ? `${t.value.toFixed(1)}°C` : '—'}</div>
                </div>
              </div>
            ))}
          </div>
        </div>
      </div>

      <div className="grid grid-3">
        <div className="card span-2">
          <div className="card-header">
            <h3>温度趋势</h3>
            <span className="sub">最近 5 分钟</span>
          </div>
          <div className="card-body">
            <TimeChart theme={theme} height={230} yFormat={(v) => `${Math.round(v)}°`} series={tempSeries} />
          </div>
        </div>
        <div className="card">
          <div className="card-header">
            <h3>磁盘空间</h3>
            <span className="sub">文件系统使用率</span>
          </div>
          <div className="card-body" style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
            {spaces.map((sp) => (
              <div key={sp.id}>
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '12.5px', marginBottom: '6px' }}>
                  <span style={{ fontWeight: 600 }}>{sp.label}</span>
                  <span className="num" style={{ color: 'var(--muted)' }}>
                    {fmtUnits(sp.used, 'GiB')} / {fmtUnits(sp.total, 'GiB')}
                  </span>
                </div>
                <div className={`meter ${sp.pct > 85 ? 'red' : sp.pct > 70 ? 'amber' : ''}`}>
                  <span style={{ width: `${Math.min(100, sp.pct)}%` }} />
                </div>
                <div style={{ marginTop: '5px', fontSize: '11px', color: 'var(--muted)' }}>
                  已用 {sp.pct.toFixed(1)}% · 可用 {fmtUnits(sp.avail, 'GiB')}
                </div>
              </div>
            ))}
            <div style={{ borderTop: '1px solid var(--border)', paddingTop: '12px' }}>
              <div style={{ fontSize: '12px', color: 'var(--muted)', marginBottom: '8px' }}>NVMe 健康</div>
              {[
                ['介质错误', nvmeMedia != null ? `${fmtNumber(nvmeMedia, 3)} /s` : '—'],
                ['异常断电', nvmeUnsafe != null ? `${Math.round(nvmeUnsafe)} 次` : '—'],
                ['通电时间', nvmePowerOn != null ? fmtUnits(nvmePowerOn, 'seconds') : '—'],
                ['通电次数', nvmeCycles != null ? `${Math.round(nvmeCycles)} 次` : '—'],
              ].map(([k, v]) => (
                <div key={k} style={{ display: 'flex', justifyContent: 'space-between', fontSize: '12px', padding: '4px 0' }}>
                  <span style={{ color: 'var(--muted)' }}>{k}</span>
                  <strong>{v}</strong>
                </div>
              ))}
            </div>
          </div>
        </div>
      </div>

      <div className="grid grid-2">
        <div className="card">
          <div className="card-header">
            <h3>Intel 核显活动</h3>
            <span className="sub">UHD 630 · 引擎占用 %</span>
            <div className="spacer" />
            <span className="pill purple">{gpuFreq != null ? fmtGpuFreq(gpuFreq) : '—'}</span>
          </div>
          <div className="card-body">
            <TimeChart theme={theme} height={200} minY={0} maxY={100} yFormat={(v) => `${Math.round(v)}%`} series={gpuChartSeries} />
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: '8px', marginTop: '12px' }}>
              {engines.map((e) => (
                <div key={e.label} className="mini-metric">
                  <div className="k">{e.label}</div>
                  <div className="v" style={{ color: e.color }}>{e.value != null ? `${e.value.toFixed(1)}%` : '—'}</div>
                </div>
              ))}
            </div>
          </div>
        </div>

        <div className="card">
          <div className="card-header">
            <h3>NVMe 与磁盘 I/O</h3>
            <span className="sub">nvme0n1</span>
            <div className="spacer" />
            <span className="pill info">利用率 {diskUtil != null ? `${diskUtil.toFixed(1)}%` : '—'}</span>
          </div>
          <div className="card-body">
            <TimeChart theme={theme} height={200} minY={0} yFormat={(v) => `${v.toFixed(1)}M`} series={diskChartSeries} />
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: '8px', marginTop: '12px' }}>
              <div className="mini-metric">
                <div className="k">读取</div>
                <div className="v">{diskRead != null ? fmtUnits(diskRead, 'KiB/s') : '—'}</div>
              </div>
              <div className="mini-metric">
                <div className="k">写入</div>
                <div className="v">{diskWrite != null ? fmtUnits(diskWrite, 'KiB/s') : '—'}</div>
              </div>
              <div className="mini-metric">
                <div className="k">IOPS</div>
                <div className="v">
                  {diskReadOps != null || diskWriteOps != null
                    ? `${Math.round(diskReadOps || 0)} / ${Math.round(diskWriteOps || 0)}`
                    : '—'}
                </div>
              </div>
              <div className="mini-metric">
                <div className="k">平均延迟</div>
                <div className="v">{diskAwait != null ? `${diskAwait.toFixed(2)} ms` : '—'}</div>
              </div>
            </div>
          </div>
        </div>
      </div>

      <div className="card">
        <div className="card-header">
          <h3>CPU 频率与功耗</h3>
          <span className="sub">Intel Core i7-8850H</span>
        </div>
        <div className="card-body">
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(180px, 1fr))', gap: '10px' }}>
            <div className="mini-metric">
              <div className="k">平均频率</div>
              <div className="v">{freqAvg != null ? fmtUnits(freqAvg, 'MHz') : '—'}</div>
            </div>
            <div className="mini-metric">
              <div className="k">封装功耗</div>
              <div className="v">{raplPower != null ? fmtUnits(raplPower, 'Watts') : '—'}</div>
            </div>
            <div className="mini-metric">
              <div className="k">核心降频累计</div>
              <div className="v">{throttle != null ? `${Math.round(throttle)} 次` : '—'}</div>
            </div>
            <div className="mini-metric">
              <div className="k">NVMe 温度趋势</div>
              <div className="v">{nvmeTemp != null ? `${nvmeTemp.toFixed(1)}°C` : '—'}</div>
            </div>
          </div>
          {nvmeTempChart.length > 0 && (
            <div style={{ marginTop: '12px' }}>
              <TimeChart theme={theme} height={140} yFormat={(v) => `${Math.round(v)}°`} series={nvmeTempChart} />
            </div>
          )}
        </div>
      </div>
    </>
  );
}
