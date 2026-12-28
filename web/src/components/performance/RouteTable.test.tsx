// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import RouteTable from './RouteTable.tsx';

afterEach(cleanup);
const previous = { request_count: 0, error_count: 0, error_rate: 0, average_ms: 0, p50_ms: 0, p95_ms: 0, p99_ms: 0 };
const base = { ...previous, previous, method: 'GET' };

it('ranks volume, tail latency and failures separately and shows sample limits', () => {
  render(<RouteTable routes={[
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
  const view = render(<RouteTable routes={[]} />);
  expect(screen.getByText(/No HTTP samples/)).toBeTruthy();
  view.rerender(<RouteTable routes={[{ ...base, request_count: 10, route_family: 'other' }]} />);
  fireEvent.click(screen.getByRole('button', { name: 'Server errors' }));
  expect(screen.getByRole('status').textContent).toContain('No server errors');
  expect(screen.getByText(/unmapped/)).toBeTruthy();
});

it('keeps browser measurements separate from 5xx signals', () => {
  render(<RouteTable browser routes={[
    { ...base, method: 'PAGE', route_family: 'catalog', request_count: 25, p95_ms: 1000, average_ms: 300,
      previous: { ...previous, request_count: 30, p95_ms: 500, average_ms: 250 } },
  ]} />);
  expect(screen.queryByText('Server errors')).toBeNull();
  expect(screen.queryByText('5xx')).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'P95 latency' }));
  expect(screen.getByText('Previous 500 ms')).toBeTruthy();
});
