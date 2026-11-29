// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import BucketManager from '../BucketManager.tsx';
import { crumbs, parentFolder } from './Breadcrumb.tsx';
import { filesHash, readFilesLocation } from './files-url.ts';
import { ListingCache } from './listing-cache.ts';
import { filterObjects } from './ObjectTable.tsx';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const last = <T,>(items: T[]): T | undefined => items[items.length - 1];
const page = (keys: string[], next = '') => ({ objects: keys.map(key => ({ key, size: 1, modified: '2026-11-01T00:00:00Z', folder: key.endsWith('/') })), next });

describe('ListingCache', () => {
  it('returns pages by bucket, folder, token and size and forgets on invalidate', () => {
    const cache = new ListingCache(2);
    const key = { bucket: 'files', prefix: 'a/', after: '', limit: 100 as const };
    cache.set(key, page(['a/1']));
    expect(cache.get(key)?.objects[0].key).toBe('a/1');
    expect(cache.get({ ...key, limit: 50 })).toBeUndefined();
    expect(cache.get({ ...key, after: 't' })).toBeUndefined();
    cache.set({ ...key, bucket: 'other' }, page(['x']));
    cache.invalidate('files');
    expect(cache.get(key)).toBeUndefined();
    expect(cache.size).toBe(1);
  });

  it('drops the least recently used page past capacity', () => {
    const cache = new ListingCache(2);
    const a = { bucket: 'b', prefix: 'a/', after: '', limit: 100 as const };
    cache.set(a, page([]));
    cache.set({ ...a, prefix: 'b/' }, page([]));
    cache.get(a);
    cache.set({ ...a, prefix: 'c/' }, page([]));
    expect(cache.get(a)).toBeDefined();
    expect(cache.get({ ...a, prefix: 'b/' })).toBeUndefined();
  });
});

describe('breadcrumb helpers', () => {
  it('splits folders and finds the parent', () => {
    expect(crumbs('media/images/').map(item => item.prefix)).toEqual(['', 'media/', 'media/images/']);
    expect(crumbs('').map(item => item.label)).toEqual(['All files']);
    expect(parentFolder('media/images/')).toBe('media/');
    expect(parentFolder('media/')).toBe('');
  });
});

describe('page filter', () => {
  it('matches names inside the current folder, ignoring case', () => {
    const objects = page(['docs/Report.pdf', 'docs/photo.jpg', 'docs/sub/']).objects;
    expect(filterObjects(objects, 'docs/', 'report').map(item => item.key)).toEqual(['docs/Report.pdf']);
    expect(filterObjects(objects, 'docs/', 'docs')).toEqual([]);
    expect(filterObjects(objects, 'docs/', '  ')).toBe(objects);
  });
});

describe('files URL state', () => {
  it('keeps other query keys and only writes files_ keys', () => {
    const hash = filesHash('#/images?page=2&q=nginx', { bucket: 'assets', folder: 'media/', size: 250 });
    expect(hash).toBe('#/images?page=2&q=nginx&files_bucket=assets&files_folder=media%2F&files_size=250');
    expect(readFilesLocation(hash)).toEqual({ bucket: 'assets', folder: 'media/', size: 250 });
    expect(filesHash(hash, { bucket: '', folder: '', size: 100 })).toBe('#/images?page=2&q=nginx');
  });

  it('ignores a page size the server would refuse', () => {
    expect(readFilesLocation('#/images?files_size=77').size).toBe(100);
  });
});

describe('FileBrowser', () => {
  let root: Root;
  let container: HTMLDivElement;
  let requests: URL[];
  let release: Array<() => void>;
  let holdRequests: boolean;

  function listing(url: URL) {
    const prefix = url.searchParams.get('prefix') ?? '';
    const after = url.searchParams.get('after') ?? '';
    if (prefix === '') return page(['docs/', 'top.txt']);
    if (prefix === 'docs/' && after === '') return page(['docs/a.txt', 'docs/deep/'], 'token-2');
    if (prefix === 'docs/' && after === 'token-2') return page(['docs/z.txt']);
    if (prefix === 'docs/deep/') return page(['docs/deep/inner.txt']);
    return page([]);
  }

  beforeEach(() => {
    requests = [];
    release = [];
    holdRequests = false;
    window.history.replaceState(null, '', '#/images?page=3');
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://files.test');
      const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
      if (url.pathname === '/api/storage/buckets') return json({ configured: true, writable: false, buckets: ['assets', 'backups'] });
      requests.push(url);
      if (holdRequests) {
        await new Promise<void>((resolve, reject) => {
          release.push(resolve);
          init?.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')));
        });
      }
      return json(listing(url));
    }));
    container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
  });

  afterEach(() => { act(() => root.unmount()); container.remove(); vi.unstubAllGlobals(); });

  async function settle() {
    for (let i = 0; i < 5; i++) await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); });
  }
  const keys = () => [...container.querySelectorAll('tbody tr')].map(row => row.getAttribute('data-key'));
  function click(label: string) {
    const button = [...container.querySelectorAll('button')].find(item => item.textContent?.trim() === label);
    if (!button) throw new Error(`no button ${label}`);
    act(() => button.click());
  }
  async function mount() {
    act(() => root.render(<BucketManager onUnauthorized={() => undefined} />));
    await settle();
  }

  it('opens folders, walks the breadcrumb and goes up', async () => {
    await mount();
    expect(keys()).toEqual(['docs/', 'top.txt']);
    click('docs');
    await settle();
    click('deep');
    await settle();
    expect(keys()).toEqual(['docs/deep/inner.txt']);
    expect(container.querySelector('[aria-current="location"]')?.textContent).toBe('deep');
    click('Go up');
    await settle();
    expect(keys()).toEqual(['docs/a.txt', 'docs/deep/']);
    click('All files');
    await settle();
    expect(keys()).toEqual(['docs/', 'top.txt']);
    expect(container.querySelector<HTMLButtonElement>('nav button')?.disabled).toBe(true);
  });

  it('shows a visited folder at once from memory and refreshes it in the background', async () => {
    await mount();
    click('docs');
    await settle();
    click('Go up');
    await settle();
    holdRequests = true;
    const before = requests.length;
    click('docs');
    // Rows are there before the background request finishes.
    expect(keys()).toEqual(['docs/a.txt', 'docs/deep/']);
    expect(requests.length).toBe(before + 1);
    release.forEach(resolve => resolve());
    await settle();
    expect(keys()).toEqual(['docs/a.txt', 'docs/deep/']);
  });

  it('keeps the old rows while a new folder loads and aborts superseded requests', async () => {
    await mount();
    holdRequests = true;
    click('docs');
    expect(keys()).toEqual(['docs/', 'top.txt']);
    expect(container.querySelector('[aria-busy="true"]')).not.toBeNull();
    const signal = last(vi.mocked(fetch).mock.calls)?.[1]?.signal;
    click('All files');
    expect(signal?.aborted).toBe(true);
    release.forEach(resolve => resolve());
    await settle();
  });

  it('pages forward and back with the continuation token', async () => {
    await mount();
    click('docs');
    await settle();
    click('Next page');
    await settle();
    expect(keys()).toEqual(['docs/z.txt']);
    expect(last(requests)?.searchParams.get('after')).toBe('token-2');
    expect(container.textContent).toContain('Showing 101–101');
    click('Previous page');
    await settle();
    expect(keys()).toEqual(['docs/a.txt', 'docs/deep/']);
    expect(container.textContent).toContain('Showing 1–2');
  });

  it('filters the page without a request', async () => {
    await mount();
    click('docs');
    await settle();
    const before = requests.length;
    const input = container.querySelector<HTMLInputElement>('input[aria-label="Filter this page"]');
    if (!input) throw new Error('no filter box');
    act(() => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set?.call(input, 'A.T');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await settle();
    expect(keys()).toEqual(['docs/a.txt']);
    expect(requests.length).toBe(before);
  });

  it('keeps bucket, folder and page size in the address and restores them', async () => {
    await mount();
    click('docs');
    await settle();
    const select = container.querySelector<HTMLSelectElement>('select[aria-label="Rows per page"]');
    if (!select) throw new Error('no size select');
    act(() => { select.value = '250'; select.dispatchEvent(new Event('change', { bubbles: true })); });
    await settle();
    expect(window.location.hash).toBe('#/images?page=3&files_bucket=assets&files_folder=docs%2F&files_size=250');
    expect(last(requests)?.searchParams.get('limit')).toBe('250');

    act(() => root.unmount());
    root = createRoot(container);
    window.history.replaceState(null, '', '#/images?page=3&files_bucket=backups&files_folder=docs%2F');
    await mount();
    expect(last(requests)?.searchParams.get('bucket')).toBe('backups');
    expect(last(requests)?.searchParams.get('prefix')).toBe('docs/');
    expect(keys()).toEqual(['docs/a.txt', 'docs/deep/']);
  });
});
