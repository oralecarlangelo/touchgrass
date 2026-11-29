import { useCallback, useEffect, useRef, useState } from 'react';

import { fetchImages, isUnauthorized, type ImageQuery, type ImagesResponse } from '@/lib/api.ts';
import { LatestRequest } from '@/lib/latest-request.ts';

export const refreshIntervalMs = 30_000;

export interface ImagesPage {
  data: ImagesResponse | null;
  loading: boolean;
  error: string | null;
  // reload reads the current view again and resolves with what came back.
  reload: () => Promise<ImagesResponse | null>;
}

// useImagesPage reads one page of images for the given view. The previous
// page stays in `data` while the next one loads, a new view cancels the
// read it replaces, and the background refresh pauses while `paused()`.
export function useImagesPage(
  query: ImageQuery,
  onUnauthorized: () => void,
  paused: () => boolean,
): ImagesPage {
  const [data, setData] = useState<ImagesResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const request = useRef(new LatestRequest<ImagesResponse | null>()).current;
  const queryRef = useRef(query);
  queryRef.current = query;
  const pausedRef = useRef(paused);
  pausedRef.current = paused;
  const unauthorizedRef = useRef(onUnauthorized);
  unauthorizedRef.current = onUnauthorized;

  const read = useCallback(() => request.run(async (signal) => {
    setLoading(true);
    try {
      const result = await fetchImages(queryRef.current, signal);
      if (signal.aborted) return null;
      setData(result);
      setError(null);
      return result;
    } catch (err) {
      if (signal.aborted) return null;
      if (isUnauthorized(err)) {
        unauthorizedRef.current();
        return null;
      }
      setError(err instanceof Error ? err.message : String(err));
      return null;
    } finally {
      if (!signal.aborted) setLoading(false);
    }
  }), [request]);

  const reload = useCallback(() => {
    request.cancel();
    return read();
  }, [read, request]);

  const key = `${query.page}|${query.perPage}|${query.q}|${query.sort}|${query.order}|${query.status}`;
  useEffect(() => {
    void reload();
  }, [key, reload]);

  useEffect(() => {
    const refresh = () => {
      if (document.hidden || pausedRef.current()) return;
      void read();
    };
    const timer = window.setInterval(refresh, refreshIntervalMs);
    document.addEventListener('visibilitychange', refresh);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, [read]);

  useEffect(() => () => request.cancel(), [request]);

  return { data, loading, error, reload };
}
