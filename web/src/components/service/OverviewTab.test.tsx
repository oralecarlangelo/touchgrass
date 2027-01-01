// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import OverviewTab from './OverviewTab.tsx';
import PerformanceTab from './PerformanceTab.tsx';
import * as api from '@/lib/api.ts';
import { serviceSnapshotStale } from '@/lib/heartbeat.ts';

const service: api.ServiceView = {
  id: 'billing-worker',
  name: 'Billing worker',
  strategy: 'recreate',
  live_color: '',
  health: 'unhealthy',
  colors: [],
  containers: [{
    id: 'worker-container',
    name: 'billing-worker-1',
    image: 'billing-worker:latest',
    sha: '',
    state: 'running',
    status: '',
    ports: [],
  }],
};
const onUnauthorized = () => undefined;

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

function stubOverviewReads() {
  return [
    vi.spyOn(api, 'fetchDeploys').mockResolvedValue([]),
    vi.spyOn(api, 'fetchNotifications').mockResolvedValue({ notifications: [], unread: 0 }),
    vi.spyOn(api, 'fetchIssues').mockResolvedValue([]),
  ];
}

describe('service health and requests', () => {
  it.each([
    { probe: { status_code: 404 }, expected: 'HTTP 404' },
    { probe: { status_code: 503 }, expected: 'HTTP 503' },
    { probe: { failure: 'timeout' }, expected: 'Request timed out' },
  ])('explains $expected alongside an independently running container', async ({ probe, expected }) => {
    stubOverviewReads();
    const checked = { checked_at: '2026-12-02T01:00:00Z', duration_ms: 124 };
    const props = { service: { ...service, health_probe: { ...probe, ...checked } }, onUnauthorized };
    const view = render(<OverviewTab {...props} />);
    expect(screen.getByText(expected, { exact: false })).toBeTruthy();
    expect(screen.getByText('running')).toBeTruthy();
    expect(screen.getByText('unhealthy')).toBeTruthy();
    expect(screen.getByText('124 ms', { exact: false })).toBeTruthy();

    view.rerender(<OverviewTab {...props} statusStale />);
    expect(screen.getByText('Stale (last known: unhealthy)')).toBeTruthy();
    expect(screen.getByText('running')).toBeTruthy();

    const recovered = { ...service, health: 'healthy', health_probe: { status_code: 200, ...checked } };
    view.rerender(<OverviewTab service={recovered} onUnauthorized={onUnauthorized} />);
    expect(screen.getByText('HTTP 200', { exact: false })).toBeTruthy();
    expect(screen.queryByText('Stale (last known: unhealthy)')).toBeNull();
    await screen.findByText('No recent notifications.');
  });

  it('shows a current timeout and its healthy neighbor from the same partial inventory', async () => {
    stubOverviewReads();
    const timeout = { checked_at: '2026-12-02T01:00:00Z', duration_ms: 500, failure: 'timeout' };
    const partial = { observed_at: timeout.checked_at, complete: false, stale: true, expired: false };
    const statusStale = serviceSnapshotStale(partial, false, true);
    const view = render(<OverviewTab service={{ ...service, health_probe: timeout }} statusStale={statusStale} onUnauthorized={onUnauthorized} />);
    expect(screen.getByText('Request timed out', { exact: false })).toBeTruthy();
    expect(screen.getByText('unhealthy')).toBeTruthy();
    expect(screen.queryByText('Showing last known container state.')).toBeNull();

    const neighbor = { ...service, id: 'payments', health: 'healthy', health_probe: { checked_at: timeout.checked_at, duration_ms: 7, status_code: 200 } };
    view.rerender(<OverviewTab service={neighbor} statusStale={statusStale} onUnauthorized={onUnauthorized} />);
    expect(screen.getByText('HTTP 200', { exact: false })).toBeTruthy();
    expect(screen.getByText('running')).toBeTruthy();
    expect(screen.queryByText('Showing last known container state.')).toBeNull();
    await screen.findByText('No recent notifications.');
  });

  it('distinguishes a disabled probe from missing evidence in an older response', async () => {
    stubOverviewReads();
    const view = render(<OverviewTab service={{ ...service, health_probe_configured: false }} onUnauthorized={onUnauthorized} />);
    expect(screen.getByText('No probe configured')).toBeTruthy();
    view.rerender(<OverviewTab service={service} onUnauthorized={onUnauthorized} />);
    expect(screen.getByText('Last check unavailable')).toBeTruthy();
    await screen.findByText('No recent notifications.');
  });

  it('aligns container reads with the chosen summary window and refreshes only on demand', async () => {
    const metrics = vi.spyOn(api, 'fetchMetrics').mockResolvedValue([]);
    const summary = vi.spyOn(api, 'fetchPerformanceSummary').mockRejectedValue(new Error('Unavailable'));
    render(<PerformanceTab serviceId={service.id} onUnauthorized={onUnauthorized} />);
    await screen.findByText('No recent samples for this range.');
    for (const hours of [1, 6, 24]) {
      if (hours !== 1) {
        fireEvent.click(screen.getByRole('button', { name: hours + 'h' }));
        await screen.findByText('No recent samples for this range.');
      }
      const index = metrics.mock.calls.length - 1;
      const [filters = {}] = summary.mock.calls[index];
      expect(metrics.mock.calls[index][1]).toBe(filters.start);
      expect(Date.parse(filters.end ?? '') - Date.parse(filters.start ?? '')).toBe(hours * 3_600_000);
      if (index > 0) expect(metrics.mock.calls[index - 1][2]?.aborted).toBe(true);
    }
    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
    await waitFor(() => expect(metrics).toHaveBeenCalledTimes(4));
  });

  it('keeps Overview and Performance reads scoped to the open tab and adds no polling', async () => {
    const overviewReads = stubOverviewReads();
    const metrics = vi.spyOn(api, 'fetchMetrics').mockResolvedValue([]);
    const summary = vi.spyOn(api, 'fetchPerformanceSummary').mockRejectedValue(new Error('Unavailable'));
    const timeline = vi.spyOn(api, 'fetchPerformanceTimeline');
    const routes = vi.spyOn(api, 'fetchPerformanceRoutes');
    const postgres = vi.spyOn(api, 'fetchPerformancePostgres');
    const redis = vi.spyOn(api, 'fetchPerformanceRedis');

    const view = render(<OverviewTab service={service} onUnauthorized={onUnauthorized} />);
    await screen.findByText('No recent notifications.');
    view.rerender(<OverviewTab service={{ ...service, health: 'healthy' }} onUnauthorized={onUnauthorized} />);
    overviewReads.forEach((read) => expect(read).toHaveBeenCalledTimes(1));
    expect(metrics).not.toHaveBeenCalled();

    vi.useFakeTimers();
    await act(async () => { await vi.advanceTimersByTimeAsync(31_000); });
    vi.useRealTimers();
    overviewReads.forEach((read) => expect(read).toHaveBeenCalledTimes(1));

    view.rerender(<PerformanceTab serviceId={service.id} onUnauthorized={onUnauthorized} />);
    await waitFor(() => expect(screen.getByText('Latest container samples')).toBeTruthy());
    expect(metrics).toHaveBeenCalledTimes(1);
    expect(summary).toHaveBeenCalledTimes(1);
    expect(screen.getByText('100% CPU represents one core.', { exact: false })).toBeTruthy();
    expect(screen.getByText('No recent samples for this range.')).toBeTruthy();

    vi.useFakeTimers();
    await act(async () => { await vi.advanceTimersByTimeAsync(31_000); });
    vi.useRealTimers();
    expect(metrics).toHaveBeenCalledTimes(1);
    expect(summary).toHaveBeenCalledTimes(1);
    for (const read of [timeline, routes, postgres, redis]) expect(read).not.toHaveBeenCalled();
    overviewReads.forEach((read) => expect(read).toHaveBeenCalledTimes(1));
  });
});
