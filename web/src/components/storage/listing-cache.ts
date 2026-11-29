import type { ObjectPage, ObjectPageSize } from '@/lib/api.ts';

export interface ListingKey {
  bucket: string;
  prefix: string;
  after: string;
  limit: ObjectPageSize;
}

export function listingKey({ bucket, prefix, after, limit }: ListingKey): string {
  return JSON.stringify([bucket, prefix, after, limit]);
}

// ListingCache keeps recently seen pages in memory so going back to a folder
// shows it at once; the caller still refreshes it in the background.
export class ListingCache {
  private readonly pages = new Map<string, { bucket: string; page: ObjectPage }>();

  constructor(private readonly capacity = 60) {}

  get(key: ListingKey): ObjectPage | undefined {
    const id = listingKey(key);
    const entry = this.pages.get(id);
    if (!entry) return undefined;
    // Refresh recency.
    this.pages.delete(id);
    this.pages.set(id, entry);
    return entry.page;
  }

  // peek reads without changing recency; safe to call while rendering.
  peek(key: ListingKey): ObjectPage | undefined {
    return this.pages.get(listingKey(key))?.page;
  }

  set(key: ListingKey, page: ObjectPage): void {
    const id = listingKey(key);
    this.pages.delete(id);
    this.pages.set(id, { bucket: key.bucket, page });
    while (this.pages.size > this.capacity) {
      const oldest = this.pages.keys().next().value;
      if (oldest === undefined) break;
      this.pages.delete(oldest);
    }
  }

  // invalidate drops every page of a bucket (or everything) after a change.
  invalidate(bucket?: string): void {
    for (const [id, entry] of this.pages) {
      if (bucket === undefined || entry.bucket === bucket) this.pages.delete(id);
    }
  }

  get size(): number {
    return this.pages.size;
  }
}
