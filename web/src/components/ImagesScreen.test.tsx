// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import ImagesScreen from './ImagesScreen.tsx';
import { defaultImageQuery, imageQueryHash, nextImageQuery, parseImageQuery } from './images/image-query.ts';
import { checkTagName, shortTag, splitImageName } from './images/image-name.ts';
import type { ImageView } from '@/lib/api.ts';
import { formatBinaryBytes } from '@/lib/format.ts';

const commit = '7df2979249401868298fc40d5dd6205ba55088e2';

function image(overrides: Partial<ImageView> = {}): ImageView {
  return {
    id: 'sha256:aaa',
    repo_tags: [`ghcr.io/owner/app:${commit}`],
    repo_digests: ['ghcr.io/owner/app@sha256:ddd'],
    size_bytes: 500_000_000,
    created_at: '2026-11-01T00:00:00Z',
    containers: 0,
    dangling: false,
    in_use: false,
    ...overrides,
  };
}

const inUse = image({ id: 'sha256:busy', repo_tags: ['ghcr.io/owner/web:v1', 'ghcr.io/owner/web:latest'], containers: 2, in_use: true });
const free = image({ id: 'sha256:free', repo_tags: ['ghcr.io/owner/api:v3', 'ghcr.io/owner/api:old'] });

function listBody(images: ImageView[], total = 121) {
  return {
    images,
    freshness: { observed_at: '2026-11-29T00:00:00Z', stale: false, last_error_category: '' },
    total,
    page: 1,
    per_page: 25,
    summary: { count: 121, size_bytes: 9e10, in_use_count: 10, unused_count: 111, dangling_count: 11, dangling_bytes: 1e9 },
  };
}

type Handler = (url: URL, init: RequestInit | undefined) => { status: number; body: unknown } | undefined;

let calls: { url: URL; method: string; body: string | undefined }[] = [];
let handler: Handler = () => undefined;

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

beforeEach(() => {
  calls = [];
  handler = () => undefined;
  window.history.replaceState(null, '', '/#/images');
  vi.stubGlobal('fetch', vi.fn(async (input: string, init?: RequestInit) => {
    const url = new URL(input, 'http://localhost');
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string | undefined });
    const custom = handler(url, init);
    if (custom !== undefined) return json(custom.status, custom.body);
    if (url.pathname === '/api/docker/images') return json(200, listBody([inUse, free]));
    if (url.pathname.startsWith('/api/docker/images/')) return json(200, { deleted: [], untagged: [] });
    // Other panels on the page are not under test here.
    return json(503, { error: 'not in this test' });
  }));
  globalThis.ResizeObserver ??= class { observe() {} unobserve() {} disconnect() {} } as unknown as typeof ResizeObserver;
  Element.prototype.scrollIntoView ??= () => undefined;
  Element.prototype.hasPointerCapture ??= () => false;
  Element.prototype.releasePointerCapture ??= () => undefined;
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const listCalls = () => calls.filter((call) => call.url.pathname === '/api/docker/images' && call.method === 'GET');

const lastList = () => { const list = listCalls(); return list[list.length - 1]; };

function openMenu(name: string) {
  const trigger = screen.getByRole('button', { name: `Actions for ${name}` });
  fireEvent.keyDown(trigger, { key: 'Enter' });
  return screen.getByRole('menu');
}

describe('image view in the address bar', () => {
  it('round-trips and omits defaults', () => {
    const query = { ...defaultImageQuery, q: 'api', status: 'unused' as const, sort: 'size' as const, page: 2, perPage: 50 };
    const hash = imageQueryHash(query);
    expect(hash).toBe('#/images?q=api&status=unused&sort=size&page=2&per_page=50');
    expect(parseImageQuery(hash)).toEqual(query);
    expect(imageQueryHash(defaultImageQuery)).toBe('#/images');
    expect(parseImageQuery('#/images?page=-3&sort=bogus&per_page=900')).toEqual({ ...defaultImageQuery, perPage: 100 });
  });

  it('starts again from page 1 when the search, filter or sort changes', () => {
    const current = { ...defaultImageQuery, page: 4 };
    expect(nextImageQuery(current, { q: 'x' }).page).toBe(1);
    expect(nextImageQuery(current, { page: 5 }).page).toBe(5);
  });
});

describe('image names', () => {
  it('splits repository and tag and shortens commit tags', () => {
    expect(splitImageName('localhost:5000/app:v1')).toEqual({ full: 'localhost:5000/app:v1', repository: 'localhost:5000/app', tag: 'v1' });
    expect(shortTag(commit)).toBe('7df297924940');
    expect(shortTag('v1.2')).toBe('v1.2');
    expect(checkTagName('my-app:v2')).toBeNull();
    expect(checkTagName('my-app')).not.toBeNull();
    expect(checkTagName('My App:v2')).not.toBeNull();
  });
});

describe('ImagesScreen', () => {
  it('reads the view from the address bar and asks the server for it', async () => {
    window.history.replaceState(null, '', '/#/images?q=api&status=unused&sort=size&order=asc&page=2&per_page=50');
    render(<ImagesScreen onUnauthorized={() => undefined} isAdmin />);
    await screen.findByText('ghcr.io/owner/api');
    const params = listCalls()[0].url.searchParams;
    expect(Object.fromEntries(params)).toEqual({ page: '2', per_page: '50', q: 'api', sort: 'size', order: 'asc', status: 'unused' });
    expect(screen.getByText('Showing 51–100 of 121')).toBeTruthy();
    expect(screen.getByText('incl. leftovers').closest('dd')?.textContent).toContain('111');
    expect((screen.getByLabelText('Search images by name') as HTMLInputElement).value).toBe('api');
  });

  it('moving to the next page keeps the rows and requests that page', async () => {
    render(<ImagesScreen onUnauthorized={() => undefined} isAdmin />);
    await screen.findByText('ghcr.io/owner/api');
    fireEvent.click(screen.getByRole('button', { name: /Next/ }));
    expect(window.location.hash).toBe('#/images?page=2');
    expect(screen.getByText('ghcr.io/owner/api')).toBeTruthy();
    await waitFor(() => expect(lastList()?.url.searchParams.get('page')).toBe('2'));
  });

  it('sorts from a column header and resets to page 1', async () => {
    window.history.replaceState(null, '', '/#/images?page=3');
    render(<ImagesScreen onUnauthorized={() => undefined} isAdmin />);
    await screen.findByText('ghcr.io/owner/api');
    fireEvent.click(screen.getByRole('button', { name: /^Size/ }));
    expect(window.location.hash).toBe('#/images?sort=size');
    await waitFor(() => expect(screen.getByRole('columnheader', { name: /Size/ }).getAttribute('aria-sort')).toBe('descending'));
  });

  it('waits for a pause in typing before searching', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      render(<ImagesScreen onUnauthorized={() => undefined} isAdmin />);
      await screen.findByText('ghcr.io/owner/api');
      const before = listCalls().length;
      fireEvent.change(screen.getByLabelText('Search images by name'), { target: { value: 'web' } });
      expect(listCalls().length).toBe(before);
      await act(async () => { vi.advanceTimersByTime(300); });
      expect(window.location.hash).toBe('#/images?q=web');
      await waitFor(() => expect(lastList()?.url.searchParams.get('q')).toBe('web'));
    } finally {
      vi.useRealTimers();
    }
  });

  it('hides actions from people who are not admins', async () => {
    render(<ImagesScreen onUnauthorized={() => undefined} isAdmin={false} />);
    await screen.findByText('ghcr.io/owner/api');
    expect(screen.queryByRole('button', { name: /Actions for/ })).toBeNull();
  });

  it('opens a read-only preview before cleanup and restores button focus on cancel', async () => {
    render(<ImagesScreen onUnauthorized={vi.fn()} isAdmin />);
    const trigger = await screen.findByRole('button', { name: /Clear leftovers/ });
    fireEvent.click(trigger);
    const dialog = await screen.findByRole('dialog');
    expect(dialog.textContent).toContain('11 images');
    expect(dialog.textContent).toContain("can't be undone");
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(document.activeElement).toBe(trigger));
    expect(calls.every(call => call.method === 'GET')).toBe(true);
  });

  it('explains the protected image conflict and keeps the dialog open', async () => {
    handler = url => url.pathname === '/api/docker/images/prune'
      ? { status: 409, body: { error: 'A protected image prevents cleanup.' } } : undefined;
    render(<ImagesScreen onUnauthorized={vi.fn()} isAdmin />);
    fireEvent.click(await screen.findByRole('button', { name: /Clear leftovers/ }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Clear leftovers' }));
    await within(dialog).findByText('A protected image prevents cleanup.');
    expect(calls.filter(call => call.method === 'POST')).toHaveLength(1);
  });

  it('disables pruning for stale image counts', async () => {
    const data = listBody([]);
    data.freshness.stale = true;
    handler = url => url.pathname === '/api/docker/images' ? { status: 200, body: data } : undefined;
    render(<ImagesScreen onUnauthorized={vi.fn()} isAdmin />);
    expect((await screen.findByRole('button', { name: /Clear leftovers/ })).hasAttribute('disabled')).toBe(true);
  });

  it('marks an image in use and will not delete it', async () => {
    render(<ImagesScreen onUnauthorized={() => undefined} isAdmin />);
    await screen.findByText('ghcr.io/owner/web');
    expect(screen.getAllByText('In use').length).toBeGreaterThan(0);
    const menu = openMenu('ghcr.io/owner/web:v1');
    const item = within(menu).getByRole('menuitem', { name: /Delete image/ });
    expect(item.getAttribute('aria-disabled')).toBe('true');
    expect(item.textContent).toContain('Used by 2 containers — stop and remove them first');
  });

  it('deletes an image and shows the server message when it refuses', async () => {
    handler = (url, init) => (init?.method === 'DELETE' && url.pathname.startsWith('/api/docker/images/')
      ? { status: 409, body: { error: 'A container started using this image.' } }
      : undefined);
    render(<ImagesScreen onUnauthorized={() => undefined} isAdmin />);
    await screen.findByText('ghcr.io/owner/api');
    fireEvent.click(within(openMenu('ghcr.io/owner/api:v3')).getByRole('menuitem', { name: /Delete image/ }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog.textContent).toContain('ghcr.io/owner/api:v3');
    expect(dialog.textContent).toContain(formatBinaryBytes(500_000_000));
    expect(dialog.textContent).toContain("can't be undone");
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete image' }));
    await within(dialog).findByText('A container started using this image.');
    const call = calls.find((c) => c.method === 'DELETE');
    expect(call?.url.pathname).toBe('/api/docker/images/sha256%3Afree');
  });

  it.each([200, 404])('removes the exact row after a %i even if the list refresh fails', async (status) => {
    let deleted = false;
    handler = (url, init) => {
      if (init?.method === 'DELETE') {
        deleted = true;
        return { status, body: status === 404 ? { code: 'not_found', error: 'Already gone' } : { deleted: 1 } };
      }
      if (deleted && url.pathname === '/api/docker/images') return { status: 503, body: { error: 'Refresh failed' } };
    };
    render(<ImagesScreen onUnauthorized={() => undefined} isAdmin />);
    await screen.findByText('ghcr.io/owner/api');
    fireEvent.click(within(openMenu('ghcr.io/owner/api:v3')).getByRole('menuitem', { name: /Delete image/ }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete image' }));
    await screen.findByText('Refresh failed');
    expect(screen.queryByText('ghcr.io/owner/api')).toBeNull();
    expect(screen.getByText('ghcr.io/owner/web')).toBeTruthy();
    expect(calls.filter((c) => c.method === 'DELETE')).toHaveLength(1);
  });

  it('adds a name and reloads the page', async () => {
    render(<ImagesScreen onUnauthorized={() => undefined} isAdmin />);
    await screen.findByText('ghcr.io/owner/api');
    fireEvent.click(within(openMenu('ghcr.io/owner/api:v3')).getByRole('menuitem', { name: /Add a name/ }));
    const field = (await screen.findByLabelText('New name')) as HTMLInputElement;
    expect(field.value).toBe('ghcr.io/owner/api:');
    const before = listCalls().length;
    fireEvent.change(field, { target: { value: 'ghcr.io/owner/api:v4' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add name' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    const call = calls.find((c) => c.method === 'POST');
    expect(call?.url.pathname).toBe('/api/docker/images/sha256%3Afree/tags');
    expect(JSON.parse(call?.body ?? '{}')).toEqual({ tag: 'ghcr.io/owner/api:v4' });
    expect(listCalls().length).toBeGreaterThan(before);
  });

  it('shows a refused name inside the dialog', async () => {
    handler = (_url, init) => (init?.method === 'POST' ? { status: 409, body: { error: 'Another image already uses that name.' } } : undefined);
    render(<ImagesScreen onUnauthorized={() => undefined} isAdmin />);
    await screen.findByText('ghcr.io/owner/api');
    fireEvent.click(within(openMenu('ghcr.io/owner/api:v3')).getByRole('menuitem', { name: /Add a name/ }));
    fireEvent.change(await screen.findByLabelText('New name'), { target: { value: 'ghcr.io/owner/web:v1' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add name' }));
    await screen.findByText('Another image already uses that name.');
  });

  it('removes the picked name', async () => {
    render(<ImagesScreen onUnauthorized={() => undefined} isAdmin />);
    await screen.findByText('ghcr.io/owner/api');
    fireEvent.click(within(openMenu('ghcr.io/owner/api:v3')).getByRole('menuitem', { name: /Remove a name/ }));
    fireEvent.click(await screen.findByLabelText('ghcr.io/owner/api:old'));
    fireEvent.click(screen.getByRole('button', { name: 'Remove name' }));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE')).toBe(true));
    const call = calls.find((c) => c.method === 'DELETE');
    expect(call?.url.pathname).toBe('/api/docker/images/sha256%3Afree/tags');
    expect(call?.url.searchParams.get('tag')).toBe('ghcr.io/owner/api:old');
  });

  it('will not remove an image’s only name', async () => {
    handler = (url) => (url.pathname === '/api/docker/images' ? { status: 200, body: listBody([image()]) } : undefined);
    render(<ImagesScreen onUnauthorized={() => undefined} isAdmin />);
    await screen.findByText('ghcr.io/owner/app');
    const menu = openMenu(`ghcr.io/owner/app:${commit}`);
    const item = within(menu).getByRole('menuitem', { name: /Remove a name/ });
    expect(item.getAttribute('aria-disabled')).toBe('true');
    expect(item.textContent).toContain("This is the image's only name. Delete the image instead.");
  });
});

it('keeps host capacity and bucket browsing independent when Docker is disabled', async () => {
  handler = url => {
    if (url.pathname === '/api/system') return { status: 200, body: { hostname: 'west', docker_polling_disabled: true } };
    if (url.pathname === '/api/docker/images') return { status: 200, body: { ...listBody([]), docker_polling_disabled: true } };
  };
  render(<ImagesScreen isAdmin onUnauthorized={vi.fn()} />);
  await screen.findByText('west');
  await waitFor(() => expect(screen.queryByText('Docker images')).toBeNull());
  expect(screen.queryByText(/Clear leftovers/)).toBeNull();
  expect(screen.getByText('Browse object storage')).toBeTruthy();
});
