import { useEffect, useRef, useState } from 'react';

import { fetchObjects, type ObjectPage } from '@/lib/api.ts';

import { listingKey, type ListingCache, type ListingKey } from './listing-cache.ts';

export interface ObjectListing {
  page: ObjectPage | null;
  // prefix is the folder the rows on screen were listed from.
  prefix: string;
  // stale is true while the rows on screen belong to an earlier folder or page.
  stale: boolean;
  loading: boolean;
}

function samePage(a: ObjectPage, b: ObjectPage): boolean {
  return a.next === b.next && JSON.stringify(a.objects) === JSON.stringify(b.objects);
}

// useObjectListing shows a cached page at once and refreshes it in the
// background; on a cache miss the previous rows stay visible until the new
// page arrives. Superseded requests are aborted. A change in `revision`
// skips the cache (after uploads, deletes or Refresh).
export function useObjectListing(
  cache: ListingCache,
  query: ListingKey | null,
  revision: number,
  onError: (err: unknown) => void,
): ObjectListing {
  const [shown, setShown] = useState<{ id: string; prefix: string; page: ObjectPage } | null>(null);
  const [loading, setLoading] = useState(false);
  const seenRevision = useRef(revision);
  const errorHandler = useRef(onError);
  errorHandler.current = onError;

  const bucket = query?.bucket ?? '';
  const prefix = query?.prefix ?? '';
  const after = query?.after ?? '';
  const limit = query?.limit;
  const id = query ? listingKey(query) : '';

  useEffect(() => {
    if (!bucket || limit === undefined) return;
    const key: ListingKey = { bucket, prefix, after, limit };
    const forced = seenRevision.current !== revision;
    seenRevision.current = revision;
    const cached = forced ? undefined : cache.get(key);
    if (cached) setShown({ id: listingKey(key), prefix, page: cached });

    const controller = new AbortController();
    setLoading(true);
    fetchObjects(bucket, prefix, after, limit, controller.signal)
      .then(page => {
        if (controller.signal.aborted) return;
        cache.set(key, page);
        // Keep the same objects when nothing changed so rows do not re-render.
        if (!cached || !samePage(cached, page)) setShown({ id: listingKey(key), prefix, page });
      })
      .catch((err: unknown) => {
        if (!controller.signal.aborted) errorHandler.current(err);
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [cache, bucket, prefix, after, limit, revision]);

  // A cached page is shown in the same render as the navigation, so going
  // back to a folder never paints the previous folder in between.
  if (query && shown?.id !== id && revision === seenRevision.current) {
    const cached = cache.peek(query);
    if (cached) return { page: cached, prefix, stale: false, loading: true };
  }

  return { page: shown?.page ?? null, prefix: shown?.prefix ?? prefix, stale: shown !== null && shown.id !== id, loading };
}
