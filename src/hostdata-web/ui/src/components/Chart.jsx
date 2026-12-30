import { useEffect, useRef } from 'preact/hooks';
import uPlot from 'uplot';
import 'uplot/dist/uPlot.min.css';
import { alpha } from '../format.js';
import { useMediaQuery } from '../hooks.js';

export function TimeChart({ series = [], height = 200, yFormat, theme = 'dark', minY, maxY, xFormat }) {
  const wrapRef = useRef(null);
  const plotRef = useRef(null);
  const narrow = useMediaQuery('(max-width: 640px)');
  const chartHeight = narrow ? Math.max(120, Math.min(220, Math.round(height * 0.78))) : height;

  useEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const valid = (series || []).filter((s) => Array.isArray(s.points) && s.points.length > 0);
    if (!valid.length) {
      if (plotRef.current) {
        plotRef.current.destroy();
        plotRef.current = null;
      }
      el.innerHTML = '';
      return;
    }
    const timeSet = new Set();
    for (const s of valid) {
      for (const p of s.points) timeSet.add(Number(p[0]));
    }
    const times = Array.from(timeSet).sort((a, b) => a - b);
    const timeIndex = new Map(times.map((t, i) => [t, i]));
    const data = [times];
    for (const s of valid) {
      const arr = new Array(times.length).fill(null);
      for (const p of s.points) {
        const v = p[1];
        arr[timeIndex.get(Number(p[0]))] = v == null || Number.isNaN(Number(v)) ? null : Number(v);
      }
      data.push(arr);
    }

    const dark = theme !== 'light';
    const gridColor = dark ? 'rgba(148,163,184,0.09)' : 'rgba(15,23,42,0.08)';
    const axisColor = dark ? '#7e90a9' : '#5d6e86';
    const font = '11px -apple-system, "PingFang SC", "Microsoft YaHei", sans-serif';

    const opts = {
      width: el.clientWidth || 600,
      height: chartHeight,
      padding: [10, 10, 0, 0],
      legend: { show: false },
      cursor: {
        drag: { x: true, y: false, setScale: false },
        points: { show: true, size: 6 },
        focus: { prox: 24 },
      },
      scales: {
        x: { time: true },
        y: {
          auto: true,
          range: (u, min, max) => {
            let lo = minY == null ? Math.min(0, min) : minY;
            let hi = maxY == null ? (max === min ? min + 1 : max * 1.12) : maxY;
            if (maxY == null) hi = Math.max(hi, lo + 1);
            return [lo, hi];
          },
        },
      },
      axes: [
        {
          stroke: axisColor,
          font,
          grid: { stroke: gridColor, width: 1 },
          ticks: { stroke: gridColor, width: 1 },
          space: 70,
          values: (u, vals) => {
            const span = (u.scales.x.max || 0) - (u.scales.x.min || 0);
            return vals.map((v) => {
              const d = new Date(v * 1000);
              if (span > 12 * 3600) return `${d.getMonth() + 1}月${d.getDate()}日`;
              if (span > 3 * 3600) {
                return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
              }
              return d.toLocaleTimeString('zh-CN', { hour12: false });
            });
          },
        },
        {
          stroke: axisColor,
          font,
          size: 62,
          grid: { stroke: gridColor, width: 1 },
          ticks: { show: false },
          values: (u, vals) => vals.map((v) => (yFormat ? yFormat(v) : String(Math.round(v * 10) / 10))),
        },
      ],
      series: [
        { label: '时间', value: (u, v) => (v == null ? '—' : new Date(v * 1000).toLocaleTimeString('zh-CN', { hour12: false })) },
        ...valid.map((s, i) => {
          const color = s.color || ['#38bdf8', '#2dd4bf', '#818cf8', '#fbbf24', '#fb7185', '#a78bfa'][i % 6];
          return {
            label: s.label || `系列 ${i + 1}`,
            stroke: color,
            width: s.width || 1.8,
            fill: s.fill === false ? undefined : alpha(color, '18'),
            points: { show: false },
            spanGaps: true,
            dash: s.dashed ? [5, 4] : undefined,
          };
        }),
      ],
    };

    let plot;
    try {
      plot = new uPlot(opts, data, el);
    } catch (e) {
      console.error('uplot error', e);
      return;
    }
    plotRef.current = plot;

    const ro = new ResizeObserver(() => {
      if (!plotRef.current || !el.clientWidth) return;
      plotRef.current.setSize({ width: el.clientWidth, height: chartHeight });
    });
    ro.observe(el);
    return () => {
      ro.disconnect();
      if (plotRef.current) {
        plotRef.current.destroy();
        plotRef.current = null;
      }
    };
  }, [series, chartHeight, theme, minY, maxY, yFormat, xFormat]);

  const valid = (series || []).filter((s) => Array.isArray(s.points) && s.points.length > 0);
  if (!valid.length) {
    return (
      <div className="chart-empty" style={{ height: `${chartHeight}px` }}>
        暂无数据
      </div>
    );
  }
  return (
    <div>
      {series.length > 1 && (
        <div className="chart-legend">
          {series.map((s, i) => (
            <span key={i}>
              <i
                className="legend-dot"
                style={{ background: s.color || ['#38bdf8', '#2dd4bf', '#818cf8', '#fbbf24', '#fb7185', '#a78bfa'][i % 6] }}
              />
              {s.label}
            </span>
          ))}
        </div>
      )}
      <div className="chart-box" ref={wrapRef} style={{ height: `${chartHeight}px` }} />
    </div>
  );
}
