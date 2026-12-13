// @vitest-environment jsdom
import { cleanup, render, screen, within } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';

import FleetScreen from './FleetScreen.tsx';
import type { FleetContainer } from '@/lib/api.ts';

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it('shows a missing metric sample time and marks retained CPU samples stale when the container is absent', async () => {
  const heartbeatAt = new Date().toISOString();
  const withoutSample: FleetContainer = {
    id: 'unknown-sample', name: 'unknown-sample-api', project: 'sample-app', managed: false,
    state: 'running', classification: 'unknown', current: true, present: true,
    health: 'running', last_seen_at: heartbeatAt, cpu_percent: 30,
    mem_bytes: 4096, mem_limit: null, restarts: 0,
    risk_counts: { critical: 0, high: 0, medium: 0, low: 0 },
  };
  const absent: FleetContainer = {
    ...withoutSample,
    id: 'absent', name: 'absent-worker', present: false, health: 'absent',
    classification: 'missing_expected', sampled_at: heartbeatAt, cpu_percent: 20,
  };
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
  vi.stubGlobal('fetch', vi.fn(async (input: string) => {
    const url = new URL(input, 'http://localhost');
    if (url.pathname !== '/api/system/containers') return new Response(null, { status: 503 });
    return Response.json({
      containers: [withoutSample, absent],
      freshness: { reconciled_at: heartbeatAt, complete: true, stale: false, observed_count: 1 },
    });
  }));

  const noop = () => undefined;
  render(<FleetScreen isAdmin={false} onUnauthorized={noop} onSelectContainer={noop} onSelectService={noop} />);

  const table = await screen.findByRole('table');
  const sampledHeader = within(table).getByRole('columnheader', { name: 'Sampled' });
  const sampledIndex = within(table).getAllByRole('columnheader').indexOf(sampledHeader);
  const row = within(table).getByRole('row', { name: /unknown-sample-api/ });
  expect(within(row).getAllByRole('cell')[sampledIndex]?.textContent).toBe('n/a');

  const cpuRow = within(screen.getByRole('list')).getByRole('button', { name: 'absent-worker' }).closest('li');
  expect(cpuRow?.textContent).toContain('Stale');
  expect(cpuRow?.querySelector('time')?.dateTime).toBe(heartbeatAt);
});

it('can show VM and Kubernetes reports without Docker or a CPU recommendation', async () => {
  const at = new Date().toISOString();
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
  vi.stubGlobal('fetch', vi.fn(async (input: string) => {
    if (new URL(input, 'http://localhost').pathname !== '/api/system') return new Response(null, { status: 503 });
    return Response.json({
      hostname: 'collector', os: 'linux', arch: 'amd64', uptime_secs: 5, load_1: null,
      cpu_percent: 0, mem_used_bytes: 100, mem_total_bytes: 200, disk_used_bytes: 100, disk_total_bytes: 300,
      self: { version: 'test', uptime_secs: 5, database_bytes: 4096 },
      docker_polling_disabled: true, host_freshness: { observed_at: at, complete: true, stale: false },
      machines: [{ name: 'east', role: 'Worker', state: 'active', cpu_percent: 0, memory_percent: 23.5 }],
      cluster: { cluster: 'pilot', namespace: 'preview', at, stale: false, deployments: [{
        name: 'website', uid: 'sample', current: 2, desired: 2, ready: 1, updated: 1, available: 1,
        scaling: { minimum: 1, maximum: 3, target: 60, limited: false },
      }] },
    });
  }));
  const noop = () => undefined;
  render(<FleetScreen isAdmin={false} onUnauthorized={noop} onSelectContainer={noop} onSelectService={noop} />);
  expect(await screen.findByText('1 ready / 2 desired')).toBeTruthy();
  expect(screen.getByText(/CPU pending/)).toBeTruthy();
  expect(screen.getByText('23.5%')).toBeTruthy();
  expect(screen.queryByText('Docker inventory heartbeat')).toBeNull();
  expect(screen.queryByText('Docker daemon')).toBeNull();
  expect(screen.queryByText('Top container CPU')).toBeNull();
});
