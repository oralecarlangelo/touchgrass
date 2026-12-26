// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import FlameGraph from './FlameGraph.tsx';

afterEach(cleanup);

it('counts recursive calls only once per sample in the function table and zooms by stack', () => {
  render(<FlameGraph stacks={[
    { frames: ['main', 'walk', 'walk'], count: 90 },
    { frames: ['main', 'walk', 'parse'], count: 10 },
    { frames: ['other', 'walk'], count: 25 },
  ]} />);
  const table = within(screen.getByRole('table'));
  expect(table.getByRole('row', { name: /walk/ }).textContent).toContain('115125');
  fireEvent.click(screen.getByRole('button', { name: /Zoom into main/ }));
  expect(screen.queryByRole('button', { name: /Zoom into other/ })).toBeNull();
  expect(table.getByRole('row', { name: /walk/ }).textContent).toContain('90100');
  fireEvent.keyDown(screen.getByRole('group', { name: /CPU stacks/ }), { key: 'Escape' });
  expect(screen.getByRole('button', { name: /Zoom into other/ })).toBeTruthy();
  fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'PARSE' } });
  expect(table.queryByRole('row', { name: /walk/ })).toBeNull();
  expect(table.getByRole('row', { name: /parse/ })).toBeTruthy();
});

it('treats names as text and shows coverage warnings', () => {
  const { container } = render(<FlameGraph stacks={[
    { frames: ['<svg onload=alert(1)>', '[unknown]'], count: 4 },
  ]} />);
  expect(container.querySelector('svg[onload]')).toBeNull();
  expect(screen.getByText(/100.0% unresolved/)).toBeTruthy();
  expect(screen.getByText(/Few samples/)).toBeTruthy();
});

it('handles an empty capture and bounds excessive stack depth', () => {
  const { rerender } = render(<FlameGraph stacks={[]} />);
  expect(screen.getByText(/No CPU samples/)).toBeTruthy();
  rerender(<FlameGraph stacks={[{ frames: Array(500).fill('loop'), count: 20 }]} />);
  expect(screen.getAllByRole('button').length).toBeLessThan(100);
  expect(screen.getByText(/truncated/i)).toBeTruthy();
});
