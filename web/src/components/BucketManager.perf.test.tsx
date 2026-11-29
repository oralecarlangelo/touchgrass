// @vitest-environment jsdom
// File browser measurement harness. Run with:
//   TG_UI_BENCH=1 npx vitest run src/components/BucketManager.perf.test.tsx
// Results are recorded in docs/superpowers/evidence/file-browser-performance.md.
import { Profiler, act, type ProfilerOnRenderCallback } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import BucketManager from './BucketManager.tsx';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const latencyMs = 40; // simulated network + server time per listing

function listing(url: URL) {
  const prefix = url.searchParams.get('prefix') ?? '';
  const limit = Number(url.searchParams.get('limit') ?? '100');
  const objects: { key: string; size: number; modified: string; folder: boolean }[] = [];
  if (prefix === '') {
    for (let i = 0; i < 10; i++) objects.push({ key: `folder-${String(i).padStart(2, '0')}/`, size: 0, modified: '', folder: true });
  }
  while (objects.length < limit) {
    const n = objects.length;
    objects.push({ key: `${prefix}item-${String(n).padStart(4, '0')}.txt`, size: 1000 + n, modified: '2026-11-01T00:00:00Z', folder: false });
  }
  return { objects, next: 'token-2' };
}

async function fakeFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  const url = new URL(String(input), 'http://bench.test');
  const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
  if (url.pathname === '/api/storage/buckets') return json({ configured: true, writable: true, buckets: ['bench-files'] });
  await new Promise<void>((resolve, reject) => {
    const timer = setTimeout(resolve, latencyMs);
    init?.signal?.addEventListener('abort', () => { clearTimeout(timer); reject(new DOMException('Aborted', 'AbortError')); });
  });
  return json(listing(url));
}

let root: Root;
let container: HTMLDivElement;
let commits: number[] = [];
const onRender: ProfilerOnRenderCallback = (_id, _phase, actualDuration) => { commits.push(actualDuration); };

async function waitFor(check: () => boolean, timeout = 5000) {
  const start = performance.now();
  while (!check()) {
    if (performance.now() - start > timeout) throw new Error('timed out');
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 1)); });
  }
}

const rowCount = () => container.querySelectorAll('tbody tr').length;
// Old UI prints full keys; the new UI prints names and tags rows with data-key.
const hasText = (text: string) => (container.textContent?.includes(text) ?? false) || container.querySelector(`[data-key="${text}"]`) !== null;
function button(...labels: string[]): HTMLButtonElement {
  const found = [...container.querySelectorAll('button')].find(item => labels.some(label => item.textContent?.trim() === label || item.getAttribute('aria-label') === label));
  if (!found) throw new Error(`no button ${labels.join('/')}`);
  return found;
}
function typeInto(input: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
  setter?.call(input, value);
  input.dispatchEvent(new Event('input', { bubbles: true }));
}
const median = (values: number[]) => { const sorted = [...values].sort((a, b) => a - b); return sorted[Math.floor(sorted.length / 2)] ?? 0; };

async function keystrokes(input: HTMLInputElement, text: string) {
  const wall: number[] = [];
  const render: number[] = [];
  for (let i = 1; i <= text.length; i++) {
    commits = [];
    const start = performance.now();
    act(() => { typeInto(input, text.slice(0, i)); });
    wall.push(performance.now() - start);
    render.push(commits.reduce((sum, value) => sum + value, 0));
  }
  return { wall: median(wall), render: median(render) };
}

describe.skipIf(!process.env.TG_UI_BENCH)('file browser measurements', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn(fakeFetch));
    window.history.replaceState(null, '', '#/images');
    container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
  });
  afterEach(() => { act(() => root.unmount()); container.remove(); vi.unstubAllGlobals(); });

  it('measures first rows, keystrokes and folder re-entry', async () => {
    const results: Record<string, string> = {};
    const t0 = performance.now();
    act(() => { root.render(<Profiler id="files" onRender={onRender}><BucketManager onUnauthorized={() => undefined} /></Profiler>); });
    await waitFor(() => rowCount() >= 100);
    results['first rows (100 entries, 40 ms fake network)'] = `${(performance.now() - t0).toFixed(1)} ms`;

    const prefixBox = container.querySelector<HTMLInputElement>('input[aria-label="Object prefix search"], input[aria-label="Go to folder"]');
    if (prefixBox) {
      const result = await keystrokes(prefixBox, 'folder-03/sub');
      results['keystroke in folder/prefix box: wall median'] = `${result.wall.toFixed(2)} ms`;
      results['keystroke in folder/prefix box: React render median'] = `${result.render.toFixed(2)} ms`;
      act(() => { typeInto(prefixBox, ''); });
    }
    const filterBox = container.querySelector<HTMLInputElement>('input[aria-label="Filter this page"]');
    if (filterBox) {
      const result = await keystrokes(filterBox, 'item-00');
      results['keystroke in page filter box: wall median'] = `${result.wall.toFixed(2)} ms`;
      results['keystroke in page filter box: React render median'] = `${result.render.toFixed(2)} ms`;
      act(() => { typeInto(filterBox, ''); });
    }

    // Typing the delete confirmation.
    act(() => { button('Delete').click(); });
    await waitFor(() => document.querySelector('input[aria-label="Confirm object key"], input[aria-label="Type the file name to confirm"]') !== null);
    const confirmBox = document.querySelector<HTMLInputElement>('input[aria-label="Confirm object key"], input[aria-label="Type the file name to confirm"]');
    if (confirmBox) {
      const result = await keystrokes(confirmBox, 'item-0010.txt');
      results['keystroke in delete confirm box: wall median'] = `${result.wall.toFixed(2)} ms`;
      results['keystroke in delete confirm box: React render median'] = `${result.render.toFixed(2)} ms`;
    }
    act(() => { document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })); });
    await waitFor(() => document.querySelector('[role="dialog"]') === null);

    // Visit a folder, go back to the top, then re-enter the same folder.
    act(() => { button('folder-03/', 'folder-03').click(); });
    await waitFor(() => hasText('folder-03/item-0010.txt'));
    act(() => { button('Root', 'Go up').click(); });
    await waitFor(() => !hasText('folder-03/item-0010.txt') && rowCount() >= 100);
    commits = [];
    const reenter = performance.now();
    act(() => { button('folder-03/', 'folder-03').click(); });
    await waitFor(() => hasText('folder-03/item-0010.txt'));
    results['re-enter visited folder'] = `${(performance.now() - reenter).toFixed(1)} ms`;

    // Does the table blank while the next page loads?
    let blanked = false;
    act(() => { button('Next page').click(); });
    blanked = rowCount() === 0;
    results['table blank while loading next page'] = blanked ? 'yes' : 'no';
    await waitFor(() => rowCount() >= 100);

    // 1000 rows per page (new UI only).
    const sizeSelect = container.querySelector<HTMLSelectElement>('select[aria-label="Rows per page"]');
    if (sizeSelect) {
      const start = performance.now();
      act(() => { sizeSelect.value = '1000'; sizeSelect.dispatchEvent(new Event('change', { bubbles: true })); });
      await waitFor(() => rowCount() >= 1000);
      results['switch to 1000 rows per page until rows shown'] = `${(performance.now() - start).toFixed(1)} ms`;
      const box = container.querySelector<HTMLInputElement>('input[aria-label="Filter this page"]');
      if (box) {
        const result = await keystrokes(box, 'item-09');
        results['keystroke in page filter box at 1000 rows: wall median'] = `${result.wall.toFixed(2)} ms`;
        results['keystroke in page filter box at 1000 rows: React render median'] = `${result.render.toFixed(2)} ms`;
      }
      const goTo = container.querySelector<HTMLInputElement>('input[aria-label="Go to folder"]');
      if (goTo) {
        const result = await keystrokes(goTo, 'folder-03/sub');
        results['keystroke in folder box at 1000 rows: wall median'] = `${result.wall.toFixed(2)} ms`;
      }
    }

    console.log(`\nFILE BROWSER RESULTS\n${Object.entries(results).map(([key, value]) => `| ${key} | ${value} |`).join('\n')}\n`);
    expect(Object.keys(results).length).toBeGreaterThan(3);
  }, 30000);
});
