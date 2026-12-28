// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { StorageUsage } from '@/lib/api';
import StoragePanel from './StoragePanel';

const gb = 1024 ** 3;
const now = '2026-12-14T00:00:00Z';
const report = {
  sampled_at: now, freshness: { observed_at: now, complete: true, stale: false },
  image_layers_bytes: 9 * gb,
  entries: [{ id: 'a', name: 'logs_data', kind: 'volume', size_bytes: null, status: 'in use', project: 'orchard' }],
  applications: [{ name: 'orchard', containers: 1, volumes: 1, writable_bytes: gb, volume_bytes: 5 * gb, unknown_sizes: 1 }],
  admission: { status: 'ready', enforced: false, reason: '' },
  backups: { available: true, raw_count: 3, raw_bytes: 15 * gb, archive_count: 12, archive_bytes: 4 * gb,
    keep_raw: 3, over_retention: 1, compression_enabled: true, latest_at: now },
  cleanup: { protected_images: 4, dangling_images: 3, dangling_bytes: 2 * gb, cache_bytes: 6 * gb,
    cache_budget_bytes: 10 * gb, cache_review_bytes: gb, cache_review_count: 22, unknown_sizes: 0 },
  capacity: {
    status: 'warning', stale: false, sampled_at: now, total_bytes: 200 * gb, free_bytes: 22 * gb,
    floor_bytes: 20 * gb, warning_bytes: 24 * gb, hours_to_floor: 48, growth_bytes_per_day: gb,
    history: [
      { sampled_at: '2026-12-13T00:00:00Z', free_bytes: 23 * gb },
      { sampled_at: '2026-12-13T12:00:00Z', free_bytes: 22.5 * gb },
      { sampled_at: now, free_bytes: 22 * gb },
    ],
  },
} satisfies StorageUsage;

function respond(usage: StorageUsage, disabled = false) {
  const request = vi.fn(async (url: string) => Response.json(url === '/api/storage/usage' ? usage : {
    hostname: 'west-1', docker_polling_disabled: disabled, disk_used_bytes: 125 * gb, disk_total_bytes: 200 * gb,
  }));
  vi.stubGlobal('fetch', request);
  return request;
}

beforeEach(() => {
  vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
    return this.tagName === 'SPAN' ? new DOMRect(0, 0, 38, 12) : new DOMRect(0, 0, 500, 128);
  });
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
});

afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.restoreAllMocks(); });

describe('storage overview', () => {
  it('separates host, app and cache measurements and labels advisory checks', async () => {
    const request = respond(report);
    render(<StoragePanel revision={0} onUnauthorized={vi.fn()} />);
    await screen.findByRole('img', { name: 'Host disk 89.0% used' });
    expect(screen.getByText('Low headroom')).toBeTruthy();
    expect(screen.getByText('2.0 GiB above limit')).toBeTruthy();
    expect(screen.getByText('48h')).toBeTruthy();
    expect(screen.getByText('Deploy with caution · Advisory')).toBeTruthy();
    expect(screen.getByRole('meter').getAttribute('aria-valuenow')).toBe('60');
    expect(screen.getByText('≥ 6.0 GiB')).toBeTruthy();
    expect(screen.getByText('1 over retention')).toBeTruthy();
    await screen.findByRole('group', { name: /Free disk space from 23.0 GiB to 22.0 GiB/ }, { timeout: 4000 });
    expect(screen.queryByRole('table')).toBeNull();
    fireEvent.click(screen.getByText('Docker storage (1)'));
    await screen.findByRole('cell', { name: 'logs_data' });
    expect(request).toHaveBeenCalledTimes(2);
  });

  it('labels each date once over 73 hours of hourly history', async () => {
    const history = Array.from({ length: 73 }, (_, i) => ({
      sampled_at: new Date(Date.parse(now) - (72 - i) * 3600000).toISOString(),
      free_bytes: (22 + (72 - i) / 24) * gb,
    }));
    respond({ ...report, capacity: { ...report.capacity, history } });
    render(<StoragePanel revision={0} onUnauthorized={vi.fn()} />);
    const chart = await screen.findByRole('group', { name: /across 73 samples/ }, { timeout: 4000 });
    await waitFor(() => {
      const labels = Array.from(chart.querySelectorAll('.recharts-xAxis-tick-labels .recharts-cartesian-axis-tick-value'), el => el.textContent);
      expect(labels.length).toBeGreaterThan(1);
      expect(new Set(labels).size).toBe(labels.length);
    });
  });

  it('hides forecasts and cleanup guidance for stale readings', async () => {
    respond({ ...report, capacity: { ...report.capacity, stale: true, history: [] }, freshness: { ...report.freshness, stale: true } });
    render(<StoragePanel revision={0} onUnauthorized={vi.fn()} />);
    await screen.findByText('Stale sample');
    expect(screen.getByText('Deploy unknown · Advisory')).toBeTruthy();
    expect(screen.getByText('Project sizes unavailable')).toBeTruthy();
    expect(screen.queryByText('48h')).toBeNull();
    expect(screen.queryByRole('meter')).toBeNull();
    expect(screen.getByText('22.0 GiB')).toBeTruthy();
  });

  it.each([undefined, 'timeout'] as const)('shows only writable layers while volumes are missing (%s)', async (category) => {
    respond({ ...report, missing: ['volumes'], freshness: { ...report.freshness, complete: false, last_error_category: category } });
    render(<StoragePanel revision={0} onUnauthorized={vi.fn()} />);
    await screen.findByText('Writable layers only');
    expect(screen.getByText('≥ 1.0 GiB')).toBeTruthy();
    expect(screen.queryByText('≥ 6.0 GiB')).toBeNull();
    expect(screen.queryByText('Volumes')).toBeNull();
    fireEvent.click(screen.getByText('All project sizes'));
    expect(screen.getByText('Containers (1) · 1.0 GiB')).toBeTruthy();
    expect(screen.queryByText(/^Volumes \(/)).toBeNull();
    if (category) {
      expect(screen.getByText('Degraded')).toBeTruthy();
    } else {
      expect(screen.getByText('Collecting')).toBeTruthy();
      expect(screen.getByText('Measuring volumes…')).toBeTruthy();
      expect(screen.queryByText(/could not be measured/)).toBeNull();
    }
  });

  it('keeps fresh cache estimates when only volumes timed out, until a refresh fails', async () => {
    respond({ ...report, applications: [], missing: ['volumes'], freshness: { ...report.freshness, complete: false, last_error_category: 'timeout' } });
    render(<StoragePanel revision={0} onUnauthorized={vi.fn()} />);
    await screen.findByText('Project sizes unavailable');
    expect(screen.getByRole('meter').getAttribute('aria-valuenow')).toBe('60');
    expect(screen.getByText('Idle cache · 24h+ (22)')).toBeTruthy();
    vi.stubGlobal('fetch', vi.fn(async () => Response.json({}, { status: 503 })));
    fireEvent.click(screen.getByRole('button', { name: 'Refresh usage' }));
    await screen.findByText('Cleanup preview unavailable');
    expect(screen.queryByRole('meter')).toBeNull();
  });

  it.each([
    { missing: ['volumes'], stale: true, cleanup: report.cleanup },
    { missing: ['volumes'], stale: false, cleanup: null },
    { missing: ['volumes', 'images'], stale: false, cleanup: report.cleanup },
    { missing: ['containers'], stale: false, cleanup: report.cleanup },
  ] satisfies (Pick<StorageUsage, 'missing' | 'cleanup'> & { stale: boolean })[])('hides incomplete cache data %#', async ({ missing, stale, cleanup }) => {
    respond({ ...report, missing, cleanup, freshness: { ...report.freshness, complete: false, stale } });
    render(<StoragePanel revision={0} onUnauthorized={vi.fn()} />);
    await screen.findByText('Cleanup preview unavailable');
    expect(screen.getByText(!stale && missing.length === 1 && missing[0] === 'volumes' ? 'Writable layers only' : 'Project sizes unavailable')).toBeTruthy();
    expect(screen.queryByRole('meter')).toBeNull();
  });

  it('does not turn a cold or partial report into free space or a cleanup estimate', async () => {
    respond({ ...report, backups: { ...report.backups, available: false }, missing: ['containers'],
      capacity: { ...report.capacity, status: 'unknown', sampled_at: null, total_bytes: null, free_bytes: null, history: [] },
      freshness: { complete: false, stale: true, observed_at: null } });
    render(<StoragePanel revision={0} onUnauthorized={vi.fn()} />);
    await screen.findByText('Backup data unavailable');
    expect(screen.queryByRole('meter')).toBeNull();
    expect(screen.queryByText(/Idle cache/)).toBeNull();
    expect(screen.queryByText('15 copies')).toBeNull();
    expect(screen.queryByText(/Deploy (?:ready|with caution)/)).toBeNull();
    expect(screen.queryByText('48h')).toBeNull();
    expect(screen.queryByText('orchard')).toBeNull();
    expect(screen.queryByText(/0 B above limit/)).toBeNull();
  });

  it.each([false, true])('shows disk risk if the admission heartbeat still reports ready (guard %s)', async (enforced) => {
    respond({ ...report, admission: { ...report.admission, enforced },
      capacity: { ...report.capacity, status: 'blocked', free_bytes: 19 * gb, hours_to_floor: null, history: [] } });
    render(<StoragePanel revision={0} onUnauthorized={vi.fn()} />);
    await screen.findByText('Below deploy limit');
    expect(screen.getByText(enforced ? 'Deploy risk · Disk' : 'Deploy risk · Disk · Advisory')).toBeTruthy();
    expect(screen.queryByText(/Deploy (?:ready|with caution|blocked)/)).toBeNull();
  });

  it('retains backup data and enforced deployment blocks with Docker disabled', async () => {
    respond({ ...report, admission: { status: 'blocked', reason: 'memory', enforced: true },
      capacity: { ...report.capacity, history: [] } }, true);
    render(<StoragePanel revision={0} onUnauthorized={vi.fn()} />);
    await screen.findByText('Deploy blocked · Memory');
    expect(screen.getByText('Archived (12)')).toBeTruthy();
    expect(screen.queryByText('Build cache')).toBeNull();
    expect(screen.getByText('Collecting disk history')).toBeTruthy();
  });

  it('retains a prior report on refresh failure without presenting it as ready', async () => {
    respond({ ...report, capacity: { ...report.capacity, history: [] } });
    render(<StoragePanel revision={0} onUnauthorized={vi.fn()} />);
    await screen.findByText('Deploy with caution · Advisory');
    vi.stubGlobal('fetch', vi.fn(async () => Response.json({}, { status: 503 })));
    fireEvent.click(screen.getByRole('button', { name: 'Refresh usage' }));
    await screen.findByText('Stale sample');
    expect(screen.queryByText(/Deploy (?:ready|with caution)/)).toBeNull();
    expect(screen.queryByRole('meter')).toBeNull();
    expect(screen.getByText('22.0 GiB')).toBeTruthy();
    respond({ ...report, capacity: { ...report.capacity, history: [] } });
    fireEvent.click(screen.getByRole('button', { name: 'Refresh usage' }));
    await waitFor(() => expect(screen.queryByText('Stale sample')).toBeNull());
    expect(screen.getByRole('meter')).toBeTruthy();
  });
});
