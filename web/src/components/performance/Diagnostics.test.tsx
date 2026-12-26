// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';

import { diagnosticHref } from '@/lib/diagnostics.ts';
import type { ResourceSample } from '@/lib/api.ts';
import FleetDiagnostics from './FleetDiagnostics.tsx';
import TargetDiagnostics from './TargetDiagnostics.tsx';

const noop = () => {};
const id = 'a'.repeat(64);
function resource(fields: Partial<ResourceSample> = {}): ResourceSample {
  return { id, name: 'generic worker', at: new Date().toISOString(), cpu: null, anon: null, anon_growth: null,
    memory: null, cache: null, limit: null, write_bps: null, oom: null, service_id: '', generation: 'v1', ...fields };
}

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it('only generates scoped diagnostics links from resource notifications', () => {
  const notification = { kind: 'resource', body: 'Warning\nTarget: host:docker', created_at: '2026-01-01T00:25:00Z' };
  expect(diagnosticHref(notification)).toBe('#/fleet?diagnostics=host%3Adocker&at=2026-01-01T00%3A25%3A00Z');
  expect(diagnosticHref({ ...notification, kind: 'security' })).toBeNull();
  expect(diagnosticHref({ ...notification, body: 'Target: ../../logs' })).toBeNull();
});

it('separates host daemons and sorts containers by available counters', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => Response.json({ enabled: true, samples: [
    resource({ id: 'host:docker', name: 'docker' }),
    resource({ cpu: 25.2, at: '2000-01-01T00:00:00Z' }),
    resource({ name: 'writer', id: 'b'.repeat(64), write_bps: 350, anon_growth: -2048 }),
    resource({ name: 'growing', id: 'c'.repeat(64), anon_growth: 1048576 }),
    resource({ name: 'flat', id: 'd'.repeat(64), anon_growth: 0 }),
  ] })));
  render(<FleetDiagnostics onUnauthorized={noop} />);
  const [, containers] = await screen.findAllByRole('table');
  const table = within(containers);
  expect(table.getAllByRole('link')[0].textContent).toBe('generic worker');
  fireEvent.click(table.getByRole('button', { name: 'Writes' }));
  expect(table.getAllByRole('link')[0].textContent).toBe('writer');
  expect(table.getByText(/Stale/)).toBeTruthy();
  expect(table.queryByText('docker')).toBeNull();
  fireEvent.click(table.getByRole('button', { name: /30m growth/ }));
  expect(table.getAllByRole('link').map((link) => link.textContent)).toEqual([
    'growing', 'flat', 'writer', 'generic worker',
  ]);
  expect(table.getByText('+1.0 MB')).toBeTruthy();
  expect(table.getByText('−2.0 KB')).toBeTruthy();
  expect(table.getByText('0 B')).toBeTruthy();
});

it('binds process samples, start and cancellation to the right generation and capture', async () => {
  let state: string | null = null;
  const fetchMock = vi.fn(async (path: string, init?: RequestInit) => {
    const profile = () => ({ id: 'capture-42', state, generation: 'v1', started_at: new Date().toISOString() });
    if (path.endsWith('/profiles')) {
      state = 'running';
      return Response.json(profile());
    }
    if (path.endsWith('/cancel')) {
      state = 'cancelled';
      return Response.json({ ok: true });
    }
    if (path.endsWith('/processes?generation=v1')) return Response.json({
      truncated: true, processes: [{ name: 'bean', pid: 98, rss: null, write_bps: 42, cpu: 1 }],
    });
    if (init?.method === 'POST') return new Response(null, { status: 400 });
    return Response.json({ samples: [resource()], ready: true, profiles: state ? [profile()] : [] });
  });
  vi.stubGlobal('fetch', fetchMock);
  render(<TargetDiagnostics id={id} canProfile onUnauthorized={noop} />);
  fireEvent.click(await screen.findByRole('button', { name: 'Sample processes' }));
  expect(await screen.findByText('bean')).toBeTruthy();
  expect(screen.getByText(/Partial coverage/)).toBeTruthy();
  fireEvent.click(screen.getByRole('button', { name: /Capture CPU/ }));
  fireEvent.click(await screen.findByRole('button', { name: 'Cancel capture' }));
  expect(await screen.findByText(/Capture cancelled/)).toBeTruthy();
  expect(fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST').map(([path, init]) => [path, init?.body])).toEqual([
    [`/api/diagnostics/${id}/profiles`, '{"generation":"v1"}'],
    [`/api/diagnostics/${id}/cancel`, '{"id":"capture-42"}'],
  ]);
});

it('prevents captures on a past incident and excludes stacks from replacement generations', async () => {
  const incident = Date.now();
  vi.stubGlobal('fetch', vi.fn(async () => Response.json({
    samples: [resource({ at: new Date(incident - 1000).toISOString() })], ready: true,
    profiles: [{ id: 'new', state: 'complete', started_at: new Date(incident).toISOString(), generation: 'v2', stacks: [] }],
  })));
  render(<TargetDiagnostics id={id} incident={incident} canProfile onUnauthorized={noop} />);
  expect(await screen.findByText(/No profile recorded/)).toBeTruthy();
  expect(screen.queryByRole('button', { name: /Capture CPU/ })).toBeNull();
  expect(screen.queryByRole('button', { name: 'Sample processes' })).toBeNull();
});

it('does not show retained profiles after an authorization failure', async () => {
  const profile = { id: 'job1', state: 'complete', generation: 'v1', started_at: new Date().toISOString(),
    stacks: [{ frames: ['fetchBatch'], count: 100 }] };
  vi.stubGlobal('fetch', vi.fn()
    .mockResolvedValueOnce(Response.json({ samples: [resource()], ready: true, profiles: [profile] }))
    .mockResolvedValueOnce(new Response(null, { status: 403 })));
  render(<TargetDiagnostics id={id} canProfile onUnauthorized={noop} />);
  expect(await screen.findByRole('button', { name: /Zoom into fetchBatch/ })).toBeTruthy();
  fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
  expect(await screen.findByRole('alert')).toBeTruthy();
  expect(screen.queryByRole('button', { name: /Zoom into fetchBatch/ })).toBeNull();
});

it('uses status-only polls while recording and fetches full stacks once the job finishes', async () => {
  vi.useFakeTimers();
  const paths: string[] = [];
  const job = { id: 'capture-job', generation: 'v1', started_at: new Date().toISOString(), state: 'running' };
  vi.stubGlobal('fetch', vi.fn(async (path: string) => {
    paths.push(path);
    if (path.endsWith('/status')) {
      if (paths.length >= 4) job.state = 'complete';
      return Response.json({ profiles: [job] });
    }
    if (path.endsWith('/profiles')) return Response.json(job);
    const profiles = job.state === 'complete' ? [{ ...job, stacks: [{ frames: ['encode'], count: 307 }] }] : [];
    return Response.json({ samples: [resource()], ready: true, profiles });
  }));
  await act(async () => { render(<TargetDiagnostics id={id} canProfile onUnauthorized={noop} />); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: /Capture CPU/ })); });
  await act(async () => { await vi.advanceTimersByTimeAsync(3000); });
  await act(async () => { await vi.advanceTimersByTimeAsync(3000); });
  await act(async () => { await vi.advanceTimersByTimeAsync(3000); });
  const base = `/api/diagnostics/${id}`;
  expect(paths).toEqual([base, base + '/profiles', base + '/status', base + '/status', base]);
  expect(screen.getByRole('button', { name: /Zoom into encode/ })).toBeTruthy();
});

it('hides profile data and process controls when host management access is revoked', async () => {
  const profile = { id: 'private', state: 'complete', generation: 'v1', started_at: new Date().toISOString(),
    stacks: [{ frames: ['encodePrivate'], count: 123 }] };
  vi.stubGlobal('fetch', vi.fn(async () => Response.json({ samples: [resource()], ready: true, profiles: [profile] })));
  const { rerender } = render(<TargetDiagnostics id={id} canProfile onUnauthorized={noop} />);
  expect(await screen.findByRole('button', { name: /Zoom into encodePrivate/ })).toBeTruthy();
  rerender(<TargetDiagnostics id={id} canProfile={false} onUnauthorized={noop} />);
  expect(await screen.findByText(/Host management access is required/)).toBeTruthy();
  expect(screen.queryByRole('button', { name: /Zoom into|Sample processes|Capture CPU/ })).toBeNull();
});
