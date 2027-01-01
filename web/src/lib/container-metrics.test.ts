import { describe, expect, it, vi } from 'vitest';
import { fetchMetrics, type Metric } from './api.ts';
import { containerSeries, latestByContainer, seriesSummary } from './container-metrics.ts';

function sample(name: string, at: string, cpu: number, memory: number, limit = 100): Metric {
  return {
    id: 1,
    service_id: 'billing',
    container_name: name,
    sampled_at: '2026-08-02T12:' + at + 'Z',
    cpu_percent: cpu,
    mem_bytes: memory,
    mem_limit: limit,
    disk_bytes: 0,
    restarts: 0,
    uptime_secs: 100,
  };
}

describe('container metrics', () => {
  it('requests the selected start and newest 10,000 samples without caching', async () => {
    const read = vi.fn().mockResolvedValue(Response.json({ metrics: [] }));
    const since = '2026-08-02T12:00:00.000Z';
    vi.stubGlobal('fetch', read);
    try {
      await fetchMetrics('billing', since);
      const [url, options] = read.mock.calls[0];
      const query = new URL(url, 'https://example.org');
      expect(query.pathname).toBe('/api/services/billing/metrics');
      expect(query.searchParams.get('since')).toBe(since);
      expect(query.searchParams.get('limit')).toBe('10000');
      expect(options.cache).toBe('no-store');
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('groups skewed and aligned observations, preserving raw latest samples and unknown memory', () => {
    const a = sample('a', '00:29.900', 112, 15);
    const b = sample('b', '00:30.100', 48, 32);
    const c = sample('a', '01:00', 180, 25, 0);
    const d = sample('b', '01:00', 100, 52);
    const rows = [c, a, b, d];
    expect(containerSeries(rows, 'all')).toMatchObject([{ cpu: 80, mem: 23.5 }, { cpu: 140, mem: 52 }]);
    expect(containerSeries(rows, ':max')).toMatchObject([{ cpu: 112, mem: 32 }, { cpu: 180, mem: 52 }]);
    expect(containerSeries(rows, 'a')).toMatchObject([{ cpu: 112, mem: 15 }, { cpu: 180, mem: null }]);
    expect(latestByContainer(rows)).toEqual([c, d]);
  });

  it('reports the peak of the selected series and preserves elapsed time across gaps', () => {
    const rows = [sample('a', '00:00', 220, 30), sample('b', '00:00', 10, 20), sample('a', '03:30', 125, 35)];
    expect(seriesSummary([])).toBeNull();
    expect(seriesSummary(containerSeries(rows, 'all'))).toMatchObject({ peak: { cpu: 125 }, longestIntervalMs: 210000 });
    expect(seriesSummary(containerSeries(rows, ':max'))?.peak.cpu).toBe(220);
    expect(seriesSummary(containerSeries(rows, 'b'))?.longestIntervalMs).toBe(0);
  });

  it('keeps separate cycles and does not compare fractional seconds lexically', () => {
    const first = sample('a', '00:00', 10, 1);
    const last = sample('a', '00:00.050', 20, 2);
    const later = sample('b', '00:28', 30, 3);
    expect(containerSeries([first, last, later], 'all')).toHaveLength(3);
    expect(latestByContainer([first, last])).toEqual([last]);
  });
});
