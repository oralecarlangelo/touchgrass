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
