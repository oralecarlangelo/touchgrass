// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import RouteTable from './RouteTable.tsx';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});
const previous = {
  request_count: 0, error_count: 0, error_rate: 0, average_ms: 0, average_upstream_ms: null, average_header_ms: null,
  average_response_bytes: 0, over_5s_count: 0, p50_ms: 0, p95_ms: 0, p99_ms: 0,
  p50_above_5s: false, p95_above_5s: false, p99_above_5s: false,
};
const base = { ...previous, previous, method: 'GET' };
const reads = { filters: { serviceId: 'orders', start: '2026-10-16T01:00:00Z', end: '2026-10-16T02:00:00Z' }, onUnauthorized: () => undefined };

function stubRoutes(routes: object[]) {
  const fetchMock = vi.fn<(path: string) => Promise<Response>>(() => Promise.resolve(Response.json({ routes })));
  vi.stubGlobal('fetch', fetchMock);

  return fetchMock;
}

it('ranks volume, tail latency and failures separately and shows sample limits', () => {
  render(<RouteTable {...reads} routes={[
    { ...base, route_family: 'catalog', request_count: 300, average_ms: 200, p95_ms: 250 },
    { ...base, route_family: 'basket', request_count: 5, average_ms: 1500, p95_ms: 2500 },
    { ...base, route_family: 'checkout', request_count: 40, average_ms: 400, p95_ms: 500, error_count: 3, error_rate: 7.5 },
  ]} />);
  const first = () => screen.getAllByRole('row')[1].textContent;
  expect(first()).toContain('catalog');
  expect(screen.getByText('1.0 min')).toBeTruthy();
  expect(screen.getByText(/Small sample/)).toBeTruthy();
  fireEvent.click(screen.getByRole('button', { name: 'P95 latency' }));
  expect(first()).toContain('basket');
  fireEvent.click(screen.getByRole('button', { name: 'Server errors' }));
  expect(first()).toContain('checkout');
  expect(within(screen.getByRole('figure')).getByText('No prior sample')).toBeTruthy();
});

it('distinguishes missing observations from successful traffic', () => {
  const view = render(<RouteTable {...reads} routes={[]} />);
  expect(screen.getByText(/No HTTP samples/)).toBeTruthy();
  view.rerender(<RouteTable {...reads} routes={[{ ...base, request_count: 10, route_family: 'other' }]} />);
  fireEvent.click(screen.getByRole('button', { name: 'Server errors' }));
  expect(screen.getByRole('status').textContent).toContain('No server errors');
  expect(screen.getByText(/unmapped/)).toBeTruthy();
});

it('keeps browser measurements separate from 5xx signals', () => {
  render(<RouteTable browser {...reads} routes={[
    { ...base, method: 'PAGE', route_family: 'catalog', request_count: 25, p95_ms: 1000, average_ms: 300,
      previous: { ...previous, request_count: 30, p95_ms: 500, average_ms: 250 } },
  ]} />);
  expect(screen.queryByText('Server errors')).toBeNull();
  expect(screen.queryByText('5xx')).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'P95 latency' }));
  expect(screen.getByText('Previous 500 ms')).toBeTruthy();
});

it('separates a percentile at 5 seconds from one above it', () => {
  render(<RouteTable {...reads} routes={[
    { ...base, route_family: 'at_limit', request_count: 50, p95_ms: 5000, p99_ms: 5000,
      previous: { ...previous, request_count: 50, p95_ms: 5000, p95_above_5s: true } },
    { ...base, route_family: 'past_limit', request_count: 30, p95_ms: 5000, p95_above_5s: true, p99_ms: 5000, p99_above_5s: true,
      previous: { ...previous, request_count: 50, p95_ms: 5000 } },
  ]} />);
  fireEvent.click(screen.getByRole('button', { name: 'P95 latency' }));
  const [, past, at] = screen.getAllByRole('row').map(row => row.textContent);
  expect(past).toContain('past_limit');
  expect(past).toContain('now > 5 s');
  expect(at).toContain('5 s');
  expect(at).toContain('was > 5 s');
  expect(screen.getByText(/rounded up to the next timing step/)).toBeTruthy();
});

it('opens server time, size and the upstream breakdown from a row', async () => {
  const fetchMock = stubRoutes([
    { ...base, route_family: 'catalog', upstream: 'blue', request_count: 30, average_ms: 300, p95_ms: 5000, p95_above_5s: true, over_5s_count: 2 },
    { ...base, route_family: 'catalog', upstream: 'none', request_count: 10, average_ms: 5, p95_ms: 10 },
  ]);
  render(<RouteTable {...reads} routes={[
    { ...base, route_family: 'catalog', request_count: 40, average_ms: 226, average_upstream_ms: 250, average_header_ms: 120,
      average_response_bytes: 2048.4, over_5s_count: 2, p95_ms: 5000, previous: { ...previous, request_count: 20, average_upstream_ms: 90 } },
  ]} />);
  const toggle = screen.getByRole('button', { name: 'Details for GET catalog' });
  expect(fetchMock).not.toHaveBeenCalled();
  expect(screen.queryByText('Server time')).toBeNull();
  fireEvent.click(toggle);
  expect(toggle.getAttribute('aria-expanded')).toBe('true');
  expect(screen.getByText('250 ms')).toBeTruthy();
  expect(screen.getByText('Previous 90 ms')).toBeTruthy();
  expect(screen.getByText('120 ms')).toBeTruthy();
  expect(screen.getByText('2.0 KB')).toBeTruthy();
  expect(screen.getByText('2 of 40')).toBeTruthy();
  const breakdown = await screen.findByRole('region', { name: 'Served by' });
  expect(within(breakdown).getByText('blue')).toBeTruthy();
  expect(within(breakdown).getByText('30 requests · average 300 ms · p95 > 5 s · 2 over 5 s')).toBeTruthy();
  expect(within(breakdown).getByText('Proxy only')).toBeTruthy();
  const query = new URL(fetchMock.mock.calls[0][0], 'http://localhost').searchParams;
  expect(Object.fromEntries(query)).toMatchObject({ method: 'GET', route_family: 'catalog', group_by: 'upstream' });
  expect(query.has('browser_kind')).toBe(false);
  fireEvent.click(toggle);
  expect(screen.queryByText('Server time')).toBeNull();
});

it('names what a browser sample waited on without server-only numbers', async () => {
  const fetchMock = stubRoutes([{ ...base, method: 'LOAD', route_family: 'catalog', upstream: 'search_request', request_count: 25 }]);
  render(<RouteTable browser {...reads} routes={[{ ...base, method: 'LOAD', route_family: 'catalog', request_count: 25 }]} />);
  fireEvent.click(screen.getByRole('button', { name: 'Details for LOAD catalog' }));
  expect(within(await screen.findByRole('region', { name: 'Waited on' })).getByText('search_request')).toBeTruthy();
  expect(screen.queryByText('Server time')).toBeNull();
  const query = new URL(fetchMock.mock.calls[0][0], 'http://localhost').searchParams;
  expect(query.get('browser_kind')).toBe('LOAD');
  expect(query.has('method')).toBe(false);
});

it('reports a failed breakdown without hiding the row numbers', async () => {
  vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(Response.json({ error: 'busy' }, { status: 500 }))));
  render(<RouteTable {...reads} routes={[{ ...base, route_family: 'catalog', request_count: 25, average_upstream_ms: 250 }]} />);
  fireEvent.click(screen.getByRole('button', { name: 'Details for GET catalog' }));
  expect(await screen.findByText(/refresh served by/)).toBeTruthy();
  expect(screen.getByText('250 ms')).toBeTruthy();
});
