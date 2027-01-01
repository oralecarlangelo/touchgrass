// @vitest-environment jsdom
import MachineFleet from "./MachineFleet.tsx";
import ClusterFleet from "./ClusterFleet.tsx";
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';

import PerformanceSummary from './performance/PerformanceSummary.tsx';
import ActivityTab from './service/ActivityTab.tsx';
import { investigationHref, readInvestigation } from '@/lib/investigation.ts';
import { isObserved } from '@/lib/runtime.ts';
import type { ServiceView } from '@/lib/api.ts';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it('keeps missing HTTP observations distinct from sampled zero', () => {
  const snapshot = { request_count: 0, error_count: 0, error_rate: 0, average_ms: 0, average_upstream_ms: null, average_header_ms: null, average_response_bytes: 0, over_5s_count: 0, p50_ms: 0, p95_ms: 0, p99_ms: 0, p50_above_5s: false, p95_above_5s: false, p99_above_5s: false };
  const summary = { ...snapshot, start: '2026-02-01T01:00:00Z', end: '2026-02-01T01:10:00Z', resolution: 'minute' as const, previous: snapshot, anomalies: [] };
  const panel = render(<PerformanceSummary summary={summary} routes={null} />);
  expect(screen.getByText(/No HTTP samples/)).toBeTruthy();
  expect(screen.queryByText('0.00%')).toBeNull();
  panel.rerender(<PerformanceSummary summary={{ ...summary, http_observed: true }} routes={null} />);
  expect(screen.getByText('0.00%')).toBeTruthy();
});

it('supports old service views and round trips explicit source and time bounds', () => {
  expect(isObserved({ strategy: 'recreate' } as ServiceView)).toBe(false);
  expect(isObserved({ health_probe: { source: 'process' } } as ServiceView)).toBe(true);
  const filters = { serviceId: 'east', source: 'sdk' as const, start: '2026-01-01T01:00:00.000Z', end: '2026-01-01T02:00:00.000Z' };
  expect(readInvestigation(investigationHref('logs', filters))).toEqual(filters);
  expect(readInvestigation('#/logs?source=invalid').source).toBeUndefined();
});

it('deduplicates within each source and sorts application and container records together', async () => {
  const now = Date.now();
  vi.stubGlobal('fetch', async (input: string) => {
    const url = new URL(input, 'http://localhost');
    const line = url.searchParams.get('source') === 'sdk'
      ? { id: 3, ts: new Date(now - 1000).toISOString(), level: 'info', message: 'app sample' }
      : { id: 3, ts: new Date(now - 2000).toISOString(), level: 'info', line: 'docker sample', container: 'web', stream: 'stdout' };
    return Response.json({ lines: [line, line], occurrences: [], deploys: [] });
  });
  render(<ActivityTab serviceId="east" onUnauthorized={vi.fn()} />);
  await screen.findByText('Logs (2)');
  expect(screen.getAllByRole('listitem').map(row => row.textContent)).toEqual([expect.stringContaining('app sample'), expect.stringContaining('docker sample')]);
});

it('keeps optional workload detail separate from stale data', () => {
  const cluster = { at: new Date().toISOString(), namespace: 'shop', cluster: 'north', stale: false,
    deployments: [{ uid: 'd', name: 'cart', desired: 2, current: 2, ready: 1, updated: 2, available: 1,
      pods: [{ uid: 'p', name: 'cart-a', phase: 'Running', ready: true, containers: [
        { name: 'app', ready: true, restarts: 2, log_status: 'sampled' as const, events: [{ at: new Date().toISOString(), event: 'warning' }] },
      ] }] }] };
  const view = render(<ClusterFleet cluster={cluster} unavailable={false} />);
  expect(screen.getByText(/Restarts 2/)).toBeTruthy();
  expect(screen.getByText(/warning/)).toBeTruthy();
  view.rerender(<ClusterFleet cluster={{ ...cluster, stale: true }} unavailable={false} />);
  expect(screen.queryByText('cart-a')).toBeNull();
  view.rerender(<MachineFleet machines={[{ name: 'west', role: 'Catalog', state: 'active', checks: [
    { name: 'database', kind: 'postgres', state: 'failed' }] }]} unavailable={false} />);
  expect(screen.getByText('Service active')).toBeTruthy();
  expect(screen.getByText('failed')).toBeTruthy();
});
