// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import CompareWindow from './CompareWindow.tsx';

afterEach(cleanup);

it('applies a chosen start only when submitted and clears it', () => {
  const onChange = vi.fn();
  const view = render(<CompareWindow value="" filters={{}} onChange={onChange} />);
  expect(screen.getByText('Compared with the period just before')).toBeTruthy();
  fireEvent.change(screen.getByLabelText(/Compare from/), { target: { value: '2026-10-16T09:00' } });
  expect(onChange).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Compare' }));
  expect(onChange).toHaveBeenCalledWith('2026-10-16T09:00');
  view.rerender(<CompareWindow value="2026-10-16T09:00" filters={{ compareStart: '2026-10-16T01:00:00Z' }} onChange={onChange} />);
  expect(screen.getByText(/the same length from/)).toBeTruthy();
  expect(screen.queryByRole('status')).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Clear' }));
  expect(onChange).toHaveBeenLastCalledWith('');
});

it('says when the chosen time no longer fits the selected range', () => {
  render(<CompareWindow value="2026-10-16T09:00" filters={{}} onChange={vi.fn()} />);
  expect(screen.getByRole('status').textContent).toContain('too recent');
});
