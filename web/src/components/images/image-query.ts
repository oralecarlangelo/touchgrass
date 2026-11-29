import type { ImageOrder, ImageQuery, ImageSort, ImageStatus } from '@/lib/api.ts';
import { hashUpdatedEvent } from '@/lib/hash.ts';

export const defaultImageQuery: ImageQuery = {
  page: 1,
  perPage: 25,
  q: '',
  sort: 'created',
  order: 'desc',
  status: 'all',
};

export const perPageChoices = [10, 25, 50, 100] as const;

const sorts: ImageSort[] = ['created', 'size', 'name', 'containers'];
const statuses: ImageStatus[] = ['all', 'in_use', 'unused', 'dangling'];

function positiveInt(value: string | null, fallback: number): number {
  if (value === null || !/^\d+$/.test(value)) return fallback;
  const parsed = Number(value);
  return parsed >= 1 ? parsed : fallback;
}

// parseImageQuery reads the view from `#/images?q=…&page=2`; unknown or
// missing values fall back to the defaults.
export function parseImageQuery(hash: string): ImageQuery {
  const index = hash.indexOf('?');
  const params = new URLSearchParams(index === -1 ? '' : hash.slice(index + 1));
  const sort = params.get('sort') as ImageSort | null;
  const order = params.get('order') as ImageOrder | null;
  const status = params.get('status') as ImageStatus | null;
  const perPage = positiveInt(params.get('per_page'), defaultImageQuery.perPage);

  return {
    page: positiveInt(params.get('page'), 1),
    perPage: Math.min(100, perPage),
    q: params.get('q') ?? '',
    sort: sort !== null && sorts.includes(sort) ? sort : defaultImageQuery.sort,
    order: order === 'asc' || order === 'desc' ? order : defaultImageQuery.order,
    status: status !== null && statuses.includes(status) ? status : defaultImageQuery.status,
  };
}

// imageQueryHash writes the view back, leaving out every default value.
export function imageQueryHash(query: ImageQuery): string {
  const params = new URLSearchParams();
  if (query.q !== '') params.set('q', query.q);
  if (query.status !== defaultImageQuery.status) params.set('status', query.status);
  if (query.sort !== defaultImageQuery.sort) params.set('sort', query.sort);
  if (query.order !== defaultImageQuery.order) params.set('order', query.order);
  if (query.page !== 1) params.set('page', String(query.page));
  if (query.perPage !== defaultImageQuery.perPage) params.set('per_page', String(query.perPage));
  const text = params.toString();
  return text === '' ? '#/images' : `#/images?${text}`;
}

// Changing what is shown starts again from page 1; only a page change keeps it.
export function nextImageQuery(current: ImageQuery, change: Partial<ImageQuery>): ImageQuery {
  const next = { ...current, ...change };
  if (change.page === undefined) next.page = 1;
  return next;
}

// writeImageQuery records the view in the address bar. Typing replaces the
// entry; other changes push one so back and forward step through views.
export function writeImageQuery(query: ImageQuery, mode: 'push' | 'replace'): void {
  // The file browser lower on the page keeps its own `files_` keys here.
  const current = window.location.hash;
  const mark = current.indexOf('?');
  const kept = new URLSearchParams();
  new URLSearchParams(mark === -1 ? '' : current.slice(mark + 1)).forEach((value, key) => {
    if (key.startsWith('files_')) kept.append(key, value);
  });
  const base = imageQueryHash(query);
  const next = kept.size === 0 ? base : `${base}${base.includes('?') ? '&' : '?'}${kept.toString()}`;
  if (current === next) return;
  if (mode === 'push') window.history.pushState(null, '', next);
  else window.history.replaceState(null, '', next);
  window.dispatchEvent(new Event(hashUpdatedEvent));
}
