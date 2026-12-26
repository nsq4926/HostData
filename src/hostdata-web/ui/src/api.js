export async function api(path, options = {}) {
  const opts = { ...options, headers: { ...(options.headers || {}) } };
  if (opts.body && typeof opts.body !== 'string') {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(opts.body);
  }
  const res = await fetch(path, opts);
  const text = await res.text();
  let data = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = text;
  }
  if (!res.ok) {
    let msg = `请求失败 (HTTP ${res.status})`;
    if (data && typeof data === 'object' && data.error) msg = data.error;
    else if (typeof data === 'string' && data.trim()) msg = data.trim().slice(0, 300);
    throw new Error(msg);
  }
  return data;
}

export const getHealth = () => api('/api/health');
export const getCatalog = (refresh = false) => api(`/api/host/catalog${refresh ? '?refresh=1' : ''}`);

export function getHostData(charts, windowSec = 300, points = 60) {
  if (!charts || charts.length === 0) return Promise.resolve({ ts: 0, series: {} });
  const q = new URLSearchParams({
    charts: charts.join(','),
    window: String(windowSec),
    points: String(points),
    group: 'average',
  });
  return api(`/api/host/data?${q.toString()}`);
}

export function getProcesses(sort = 'cpu', limit = 80) {
  const q = new URLSearchParams({ sort, limit: String(limit) });
  return api(`/api/host/processes?${q.toString()}`);
}

export const getServices = () => api('/api/host/services');

export const getFanOverview = () => api('/api/fan/overview');
export const getFanProfiles = () => api('/api/fan/profiles');
export const controlFan = (body) => api('/api/fan/control', { method: 'PUT', body });

export function callFunction(name, body = {}) {
  const q = new URLSearchParams({ name });
  return api(`/api/host/function?${q.toString()}`, { method: 'POST', body });
}
