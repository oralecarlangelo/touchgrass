import { useCallback, useEffect, useMemo, useState } from 'react';

import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { fetchBuckets, isUnauthorized, type BucketConnection, type BucketObject, type ObjectPageSize } from '@/lib/api';

import { Breadcrumb } from './Breadcrumb.tsx';
import { DeleteDialog } from './DeleteDialog.tsx';
import { FilesToolbar } from './FilesToolbar.tsx';
import { readFilesLocation, writeFilesLocation } from './files-url.ts';
import { ListingCache } from './listing-cache.ts';
import { ObjectTable } from './ObjectTable.tsx';
import { SetupForm } from './SetupForm.tsx';
import { useObjectListing } from './use-object-listing.ts';

interface Position {
  bucket: string;
  prefix: string;
  size: ObjectPageSize;
  // tokens[i] is the continuation token that opens page i; tokens[0] is ''.
  tokens: string[];
  index: number;
}

function at(bucket: string, prefix: string, size: ObjectPageSize): Position {
  return { bucket, prefix, size, tokens: [''], index: 0 };
}

export function directoryOf(prefix: string): string {
  return prefix.slice(0, prefix.lastIndexOf('/') + 1);
}

export default function FileBrowser({ onUnauthorized }: { onUnauthorized: () => void }) {
  const [connection, setConnection] = useState<BucketConnection | null>(null);
  const [editing, setEditing] = useState(false);
  const [error, setError] = useState('');
  const [position, setPosition] = useState<Position>(() => { const saved = readFilesLocation(); return at(saved.bucket, saved.folder, saved.size); });
  const [revision, setRevision] = useState(0);
  const [selected, setSelected] = useState<BucketObject | null>(null);
  const [cache] = useState(() => new ListingCache());

  const fail = useCallback((err: unknown) => {
    if (isUnauthorized(err)) onUnauthorized();
    else setError(err instanceof Error ? err.message : String(err));
  }, [onUnauthorized]);

  const adopt = useCallback((value: BucketConnection, keepPlace: boolean) => {
    setConnection(value);
    setPosition(current => keepPlace && value.buckets.includes(current.bucket) ? current : at(value.buckets[0] ?? '', '', current.size));
  }, []);

  useEffect(() => {
    let active = true;
    fetchBuckets().then(value => { if (active) adopt(value, true); }).catch(fail);
    return () => { active = false; };
  }, [adopt, fail]);

  const ready = connection !== null && connection.configured && !editing && position.bucket !== '';
  useEffect(() => {
    if (ready) writeFilesLocation({ bucket: position.bucket, folder: position.prefix, size: position.size });
  }, [ready, position.bucket, position.prefix, position.size]);

  const query = useMemo(() => ready
    ? { bucket: position.bucket, prefix: position.prefix, after: position.tokens[position.index] ?? '', limit: position.size }
    : null, [ready, position]);
  const listing = useObjectListing(cache, query, revision, fail);
  const next = listing.page?.next ?? '';

  const navigate = useCallback((prefix: string) => { setError(''); setPosition(current => at(current.bucket, prefix, current.size)); }, []);
  const chooseBucket = useCallback((bucket: string) => { setError(''); setPosition(current => at(bucket, '', current.size)); }, []);
  const chooseSize = useCallback((size: ObjectPageSize) => setPosition(current => at(current.bucket, current.prefix, size)), []);
  const previous = useCallback(() => setPosition(current => ({ ...current, index: Math.max(0, current.index - 1) })), []);
  const forward = useCallback(() => {
    if (!next) return;
    setPosition(current => ({ ...current, tokens: [...current.tokens.slice(0, current.index + 1), next], index: current.index + 1 }));
  }, [next]);
  const bucket = position.bucket;
  const refresh = useCallback(() => { setError(''); cache.invalidate(bucket); setRevision(value => value + 1); }, [cache, bucket]);
  const editConnection = useCallback(() => setEditing(true), []);
  const closeDelete = useCallback(() => setSelected(null), []);
  const deleted = useCallback(() => { setSelected(null); refresh(); }, [refresh]);

  const directory = directoryOf(position.prefix);
  const nameStart = position.prefix.slice(directory.length);

  return <Card><CardHeader><CardTitle>Files</CardTitle></CardHeader><CardContent className="space-y-4">
    {error && <p role="alert" className="text-destructive text-sm">{error}</p>}
    {connection === null ? <p>Loading connection…</p> : (!connection.configured || editing)
      ? <SetupForm canCancel={editing} onCancel={() => setEditing(false)} onError={fail} onSaved={value => { setEditing(false); cache.invalidate(); adopt(value, false); setRevision(v => v + 1); }} />
      : <>
        <FilesToolbar buckets={connection.buckets} bucket={bucket} prefix={position.prefix} directory={directory} writable={connection.writable} loading={listing.loading}
          onBucket={chooseBucket} onNavigate={navigate} onRefresh={refresh} onEditConnection={editConnection} onChanged={refresh} onError={fail} />
        <Breadcrumb directory={directory} nameStart={nameStart} onNavigate={navigate} />
        <ObjectTable bucket={bucket} directory={directoryOf(listing.prefix)} page={listing.page} stale={listing.stale} loading={listing.loading} writable={connection.writable}
          pageIndex={position.index} size={position.size}
          onOpen={navigate} onDelete={setSelected} onPrevious={previous} onNext={forward} onSize={chooseSize} onError={fail} />
      </>}
    <DeleteDialog bucket={bucket} item={selected} onClose={closeDelete} onDeleted={deleted} onError={fail} />
  </CardContent></Card>;
}
