export function clamp(v, lo, hi) {
  return Math.max(lo, Math.min(hi, v));
}

export function fmtBytes(n, digits = 1) {
  if (n == null || Number.isNaN(Number(n))) return '—';
  n = Number(n);
  const abs = Math.abs(n);
  if (abs < 1024) return `${n.toFixed(0)} B`;
  const units = ['KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
  let i = -1;
  do {
    n /= 1024;
    i++;
  } while (Math.abs(n) >= 1024 && i < units.length - 1);
  return `${n.toFixed(abs >= 100 ? 0 : digits)} ${units[i]}`;
}

export function fmtBytesRate(n) {
  if (n == null || Number.isNaN(Number(n))) return '—';
  return `${fmtBytes(n, 1)}/s`;
}

export function fmtUptime(sec) {
  if (sec == null || Number.isNaN(Number(sec))) return '—';
  sec = Math.max(0, Math.floor(Number(sec)));
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d} 天 ${h} 小时`;
  if (h > 0) return `${h} 小时 ${m} 分`;
  return `${m} 分钟`;
}

export function fmtDurationShort(sec) {
  if (sec == null) return '—';
  sec = Number(sec);
  if (sec >= 86400 * 365) return `${(sec / (86400 * 365)).toFixed(1)} 年`;
  if (sec >= 86400) return `${(sec / 86400).toFixed(1)} 天`;
  if (sec >= 3600) return `${(sec / 3600).toFixed(1)} 小时`;
  if (sec >= 60) return `${(sec / 60).toFixed(0)} 分钟`;
  return `${sec.toFixed(0)} 秒`;
}

export function fmtGpuFreq(v) {
  if (v == null || Number.isNaN(Number(v))) return '—';
  const n = Number(v);
  // The Intel GPU collector reports GHz-like fractional values under an MHz label.
  if (n > 0 && n < 50) return `${n.toFixed(2)} GHz`;
  return fmtUnits(n, 'MHz');
}

export function tempLabelZh(label) {
  const l = String(label || '');
  const low = l.toLowerCase();
  if (low.includes('package id 0')) return 'CPU 封装温度';
  if (low.includes('cputin')) return '主板 CPU 温度';
  if (low.includes('auxtin3')) return '主板 AUXTIN3';
  if (low.includes('peci')) return 'PECI 温度';
  if (low.includes('composite')) return 'NVMe 温度';
  if (/^core\s+\d+/i.test(l)) return l.replace(/^core/i, 'CPU 核心');
  return l;
}

export function fmtNumber(n, digits = 1) {
  if (n == null || Number.isNaN(Number(n))) return '—';
  const v = Number(n);
  if (Math.abs(v) >= 1000) return v.toLocaleString('zh-CN', { maximumFractionDigits: 0 });
  if (Math.abs(v) >= 100) return v.toFixed(0);
  return v.toFixed(digits);
}

export function fmtUnits(v, units = '', digits = 1) {
  if (v == null || Number.isNaN(Number(v))) return '—';
  v = Number(v);
  const u = (units || '').toLowerCase();
  if (!u) return fmtNumber(v, digits);
  if (u.includes('percentage') || u === '%' || u.includes('% of time')) return `${v.toFixed(digits)}%`;
  if (u.includes('celsius') || u.includes('°c')) return `${v.toFixed(1)}°C`;
  if (u.includes('rotations per minute')) return `${Math.round(v)} RPM`;
  if (u === 'mib') {
    return v >= 1024 ? `${(v / 1024).toFixed(2)} GiB` : `${v.toFixed(v >= 100 ? 0 : 1)} MiB`;
  }
  if (u === 'gib') return `${v.toFixed(2)} GiB`;
  if (u === 'kib/s') {
    return v >= 1024 ? `${(v / 1024).toFixed(2)} MiB/s` : `${v.toFixed(v >= 100 ? 0 : 1)} KiB/s`;
  }
  if (u === 'mib/s') return v >= 1024 ? `${(v / 1024).toFixed(2)} GiB/s` : `${v.toFixed(1)} MiB/s`;
  if (u === 'kilobits/s') {
    return v >= 1000 ? `${(v / 1000).toFixed(2)} Mbps` : `${v.toFixed(0)} kbps`;
  }
  if (u === 'megabits/s') return v >= 1000 ? `${(v / 1000).toFixed(2)} Gbps` : `${v.toFixed(1)} Mbps`;
  if (u === 'bytes') return fmtBytes(v);
  if (u === 'bytes/s') return fmtBytesRate(v);
  if (u === 'mhz') return v >= 1000 ? `${(v / 1000).toFixed(2)} GHz` : `${v.toFixed(0)} MHz`;
  if (u === 'watts') return `${v.toFixed(1)} W`;
  if (u === 'seconds') return fmtDurationShort(v);
  if (u === 'operations/s') return `${fmtNumber(v, 0)} IOPS`;
  if (u === 'milliseconds/operation') return `${v.toFixed(2)} ms`;
  if (u === 'errors/s') return `${v.toFixed(3)} /s`;
  if (u === 'entries/s') return `${v.toFixed(3)} /s`;
  if (u === 'cycles' || u === 'shutdowns') return fmtNumber(v, 0);
  if (u === 'state') return v > 0 ? '异常' : '正常';
  return `${fmtNumber(v, digits)} ${units}`;
}

export function tempTone(t) {
  if (t == null) return '';
  if (t >= 80) return 'hot';
  if (t >= 65) return 'warm';
  return '';
}

export function pctTone(p) {
  if (p == null) return '';
  if (p >= 90) return 'red';
  if (p >= 70) return 'amber';
  return '';
}

export function serviceStateLabel(state) {
  switch (state) {
    case 'active':
      return '运行中';
    case 'inactive':
      return '未运行';
    case 'failed':
      return '失败';
    case 'activating':
      return '启动中';
    case 'deactivating':
      return '停止中';
    default:
      return state || '未知';
  }
}

export function fmtClock(date = new Date()) {
  return date.toLocaleTimeString('zh-CN', { hour12: false });
}

export function fmtDateTime(ts) {
  if (!ts) return '—';
  let d;
  if (typeof ts === 'number') {
    d = new Date(ts > 1e12 ? ts : ts * 1000);
  } else {
    d = new Date(ts);
  }
  if (Number.isNaN(d.getTime())) return String(ts);
  return d.toLocaleString('zh-CN', {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  });
}

export function fmtLogTime(ts) {
  if (!ts) return '—';
  let d;
  if (typeof ts === 'number') {
    // Journal timestamps are microseconds since epoch.
    d = new Date(ts > 1e14 ? ts / 1000 : ts > 1e11 ? ts : ts * 1000);
  } else {
    const s = String(ts);
    if (/^\d+$/.test(s)) {
      const n = Number(s);
      d = new Date(n > 1e14 ? n / 1000 : n > 1e11 ? n : n * 1000);
    } else {
      d = new Date(s);
    }
  }
  if (Number.isNaN(d.getTime())) return String(ts);
  const pad = (n) => String(n).padStart(2, '0');
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export const PALETTE = [
  '#38bdf8',
  '#2dd4bf',
  '#818cf8',
  '#fbbf24',
  '#fb7185',
  '#a78bfa',
  '#34d399',
  '#f472b6',
  '#60a5fa',
  '#f97316',
];

export const PALETTE_SOFT = [
  '#38bdf855',
  '#2dd4bf55',
  '#818cf855',
  '#fbbf2455',
  '#fb718555',
  '#a78bfa55',
  '#34d39955',
  '#f472b655',
  '#60a5fa55',
  '#f9731655',
];

export function alpha(hex, a = '22') {
  if (!hex || !hex.startsWith('#')) return hex;
  if (hex.length === 7) return hex + a;
  return hex;
}
