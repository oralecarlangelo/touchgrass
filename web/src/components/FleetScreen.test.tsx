// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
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

it('shows coverage beyond the page and drills into exact projects without another inventory poll', async () => {
  const at = new Date().toISOString();
  const counts = { recent: 0, stale: 0, missing: 0, stopped: 0, absent: 0, managed: 0 };
  const coverage = {
    as_of: at,
    projects: [
      { ...counts, project: 'shop', recent: 40, managed: 2 },
      { ...counts, project: 'shop-dev', stale: 1, missing: 1, stopped: 2, absent: 1 },
      { ...counts, project: '', recent: 1 },
    ],
  };
  const requests: URLSearchParams[] = [];
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
  vi.stubGlobal('fetch', vi.fn(async (input: string) => {
    const url = new URL(input, 'http://localhost');
    if (url.pathname !== '/api/system/containers') return new Response(null, { status: 503 });
    requests.push(url.searchParams);
    return Response.json({
      containers: [], coverage,
      freshness: { reconciled_at: at, complete: false, stale: true, observed_count: 45 },
    });
  }));

  const noop = () => undefined;
  render(<FleetScreen isAdmin={false} onUnauthorized={noop} onSelectContainer={noop} onSelectService={noop} />);

  const summary = (await screen.findByText('Project coverage')).closest('summary')!;
  expect(summary.textContent).toContain('2 Compose projects + standalone');
  expect(summary.textContent).toContain('Last known');
  expect(summary.textContent).toContain('41/43 running with recent samples');
  expect(summary.textContent).toContain('1 stale');
  expect(summary.textContent).toContain('1 without samples');
  expect(summary.textContent).toContain('2 stopped');
  expect(summary.textContent).toContain('1 absent');
  expect(summary.textContent).toContain('2 managed');
  fireEvent.click(summary);
  fireEvent.change(screen.getByLabelText('Search projects'), { target: { value: 'SHOP-DEV' } });
  expect(screen.queryByRole('button', { name: /^shop / })).toBeNull();
  expect(requests).toHaveLength(1);
  expect(requests[0].get('coverage')).toBe('projects');
  fireEvent.click(screen.getByRole('button', { name: /^shop-dev/ }));
  await waitFor(() => expect(requests[1]?.get('project')).toBe('shop-dev'));
  expect(requests[1].get('offset')).toBe('0');
  fireEvent.click(summary);
  fireEvent.click(screen.getByRole('button', { name: /^Standalone containers/ }));
  await waitFor(() => expect(requests[2]?.get('project')).toBe(''));
  fireEvent.click(screen.getByRole('button', { name: 'Clear project' }));
  await waitFor(() => expect(requests[3]?.has('project')).toBe(false));
  expect(requests).toHaveLength(4);
  expect(screen.queryByRole('button', { name: 'Manage' })).toBeNull();
});
