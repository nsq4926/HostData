export function seriesOf(data, chartId) {
  return data?.series?.[chartId] || null;
}

export function colIndex(series, name) {
  if (!series?.labels) return -1;
  return series.labels.indexOf(name);
}

export function latestRaw(series, dim) {
  if (!series?.data?.length) return null;
  const i = dim ? colIndex(series, dim) : 1;
  if (i < 0) return null;
  const row = series.data[series.data.length - 1];
  const v = row?.[i];
  if (v == null) return null;
  const n = Number(v);
  return Number.isNaN(n) ? null : n;
}

export function latest(series, dim) {
  return latestRaw(series, dim);
}

export function latestTime(series) {
  if (!series?.data?.length) return null;
  const row = series.data[series.data.length - 1];
  return row?.[0] ?? null;
}

export function extract(series, dim) {
  if (!series?.labels) return [];
  const i = colIndex(series, dim);
  if (i < 0) return [];
  return series.data
    .map((row) => [Number(row[0]), row[i] == null ? null : Number(row[i])])
    .filter((p) => Number.isFinite(p[0]));
}

export function sumDims(series, dims) {
  if (!series?.labels) return [];
  const idx = dims.map((d) => colIndex(series, d)).filter((i) => i >= 0);
  return series.data
    .map((row) => {
      let sum = 0;
      let any = false;
      for (const i of idx) {
        const v = row[i];
        if (v != null && Number.isFinite(Number(v))) {
          sum += Number(v);
          any = true;
        }
      }
      return [Number(row[0]), any ? sum : null];
    })
    .filter((p) => Number.isFinite(p[0]));
}

export function allDimsExcept(series, exclude = []) {
  if (!series?.labels) return [];
  return series.labels.slice(1).filter((l) => !exclude.includes(l));
}

export function lastValue(series) {
  if (!series?.data?.length) return null;
  const row = series.data[series.data.length - 1];
  if (!row) return null;
  for (let i = row.length - 1; i >= 1; i--) {
    const v = row[i];
    if (v != null && Number.isFinite(Number(v))) return Number(v);
  }
  return null;
}

export function deltaValue(series, dim) {
  const pts = extract(series, dim).filter((p) => p[1] != null);
  if (pts.length < 2) return 0;
  return pts[pts.length - 1][1] - pts[pts.length - 2][1];
}

// Convert a raw Netdata table/function response (columns + data rows) to objects.
export function tableRows(env) {
  if (!env?.columns || !Array.isArray(env.data)) return [];
  const cols = Object.entries(env.columns).map(([key, meta]) => ({
    key,
    name: meta?.name || key,
    index: meta?.index,
    type: meta?.type,
  }));
  return env.data.map((row) => {
    const obj = {};
    for (const c of cols) {
      obj[c.key] = row[c.index];
    }
    return obj;
  });
}

export function tableColumns(env) {
  if (!env?.columns) return [];
  return Object.entries(env.columns)
    .map(([key, meta]) => ({
      key,
      name: meta?.name || key,
      index: meta?.index ?? 0,
      type: meta?.type,
      visible: meta?.visible,
    }))
    .sort((a, b) => a.index - b.index);
}

export function pickColumn(columns, needles) {
  for (const needle of needles) {
    const n = needle.toLowerCase();
    const hit = columns.find(
      (c) => c.key.toLowerCase() === n || c.key.toLowerCase().includes(n) || (c.name || '').toLowerCase().includes(n)
    );
    if (hit) return hit;
  }
  return null;
}
