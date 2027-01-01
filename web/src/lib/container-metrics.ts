import type { Metric } from './api.ts';

export function latestByContainer(metrics: Metric[]): Metric[] {
  const latest = new Map<string, Metric>();
  for (const metric of metrics) {
    const current = latest.get(metric.container_name);
    if (!current || Date.parse(metric.sampled_at) > Date.parse(current.sampled_at)) {
      latest.set(metric.container_name, metric);
    }
  }
  return [...latest.values()];
}

export function memPercent(metric: Metric): number | null {
  return metric.mem_limit > 0 ? (metric.mem_bytes / metric.mem_limit) * 100 : null;
}

// Older collectors timestamped containers separately. Allow less than half a
// 30-second interval of skew, never combining two readings for one container.
export function containerSeries(metrics: Metric[], container: string) {
  const maximum = container === ':max';
  const rows = metrics
    .filter((metric) => container === 'all' || maximum || metric.container_name === container)
    .map((metric) => ({ metric, time: Date.parse(metric.sampled_at) }))
    .sort((a, b) => a.time - b.time);

  const timeLabel = new Intl.DateTimeFormat(undefined, {
    hour: '2-digit', minute: '2-digit', second: '2-digit',
  });
  const points = [];
  for (let i = 0; i < rows.length;) {
    const start = rows[i].time;
    const names = new Set<string>();
    let cpu = 0;
    let mem = 0;
    let memCount = 0;
    do {
      const metric = rows[i].metric;
      names.add(metric.container_name);
      cpu = maximum ? Math.max(cpu, metric.cpu_percent) : cpu + metric.cpu_percent;
      const memory = memPercent(metric);
      if (memory !== null) {
        mem = maximum ? Math.max(mem, memory) : mem + memory;
        memCount++;
      }
      i++;
    } while (i < rows.length && rows[i].time - start < 15_000 && !names.has(rows[i].metric.container_name));

    points.push({
      time: start,
      at: timeLabel.format(start),
      cpu: Number((maximum ? cpu : cpu / names.size).toFixed(1)),
      mem: memCount === 0 ? null : Number((maximum ? mem : mem / memCount).toFixed(1)),
    });
  }
  return points;
}

export function seriesSummary(points: ReturnType<typeof containerSeries>) {
  if (points.length === 0) return null;
  let peak = points[0];
  let longestIntervalMs = 0;
  for (let i = 1; i < points.length; i++) {
    if (points[i].cpu > peak.cpu) peak = points[i];
    longestIntervalMs = Math.max(longestIntervalMs, points[i].time - points[i - 1].time);
  }
  return { peak, longestIntervalMs };
}
