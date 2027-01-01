import { memo, useDeferredValue, useMemo, useState } from 'react';

import { Button, buttonVariants } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { objectAction, objectPageSizes, type BucketObject, type ObjectPage, type ObjectPageSize } from '@/lib/api';
import { formatBinaryBytes, formatTime } from '@/lib/format';
import { cn } from '@/lib/utils';

// Rows the browser lays out only when scrolled near (no extra dependency).
// Row buttons use precomputed classes: merging Tailwind classes for every
// button of every row was a measurable part of rendering a page.
const folderClass = cn(buttonVariants({ variant: 'link', className: 'h-auto px-0' }));
const downloadClass = cn(buttonVariants({ variant: 'outline', size: 'sm' }));
const deleteClass = cn(buttonVariants({ variant: 'destructive', size: 'sm' }));
const rowStyle = { contentVisibility: 'auto', containIntrinsicSize: 'auto 44px' } as const;

export function filterObjects(objects: BucketObject[], directory: string, text: string): BucketObject[] {
  const needle = text.trim().toLowerCase();
  if (!needle) return objects;
  return objects.filter(item => item.key.slice(directory.length).toLowerCase().includes(needle));
}

interface ObjectTableProps {
  bucket: string;
  directory: string;
  page: ObjectPage | null;
  stale: boolean;
  loading: boolean;
  writable: boolean;
  pageIndex: number;
  size: ObjectPageSize;
  onOpen: (prefix: string) => void;
  onDelete: (item: BucketObject) => void;
  onPrevious: () => void;
  onNext: () => void;
  onSize: (size: ObjectPageSize) => void;
  onError: (err: unknown) => void;
}

// ObjectTable owns the page filter; each row is memoized, so typing in the
// filter or elsewhere only re-renders rows whose visibility changed.
export const ObjectTable = memo(function ObjectTable(props: ObjectTableProps) {
  const { bucket, directory, page, stale, loading, writable, pageIndex, size, onOpen, onDelete, onPrevious, onNext, onSize, onError } = props;
  const [filter, setFilter] = useState('');
  const deferredFilter = useDeferredValue(filter);
  const objects = page?.objects;
  const visible = useMemo(() => filterObjects(objects ?? [], directory, deferredFilter), [objects, directory, deferredFilter]);

  if (!page) return <p role="status">{loading ? 'Loading files…' : 'No files to show.'}</p>;

  const first = pageIndex * size + 1;
  const last = pageIndex * size + page.objects.length;
  const bytes = page.objects.reduce((sum, item) => sum + (item.folder ? 0 : item.size), 0);
  const busy = stale && loading;

  return <div className="space-y-2">
    <div className="flex flex-wrap items-center gap-3">
      <Input className="max-w-72" aria-label="Filter this page" placeholder="Filter this page" value={filter} onChange={event => setFilter(event.target.value)} />
      <p className="text-muted-foreground text-xs" role="status">
        {page.objects.length === 0 ? 'Nothing here' : `Showing ${first}–${last}`}
        {deferredFilter.trim() && ` · ${visible.length} match “${deferredFilter.trim()}”`}
        {` · ${formatBinaryBytes(bytes)} in files on this page`}
        {loading && (stale ? ' · Loading…' : ' · Checking for changes…')}
      </p>
    </div>
    <div className={`max-h-[32rem] overflow-auto transition-opacity ${busy ? 'opacity-50' : ''}`} aria-busy={busy}>
      <table className="w-full text-left text-sm">
        <thead><tr><th className="p-2">Name</th><th className="p-2">Size</th><th className="p-2">Changed</th><th className="p-2"><span className="sr-only">Actions</span></th></tr></thead>
        <tbody>{visible.map(item => <ObjectRow key={item.key} item={item} bucket={bucket} directory={directory} writable={writable} onOpen={onOpen} onDelete={onDelete} onError={onError} />)}</tbody>
      </table>
      {page.objects.length === 0 && <p className="py-4">This folder is empty.</p>}
      {page.objects.length > 0 && visible.length === 0 && <p className="py-4">Nothing on this page matches the filter.</p>}
    </div>
    <div className="flex flex-wrap items-center gap-2">
      <Button variant="outline" disabled={pageIndex === 0} onClick={onPrevious}>Previous page</Button>
      <Button variant="outline" disabled={!page.next || stale} onClick={onNext}>Next page</Button>
      <label className="text-sm">Rows per page <select aria-label="Rows per page" className="bg-background rounded border p-1" value={size} onChange={event => onSize(Number(event.target.value) as ObjectPageSize)}>{objectPageSizes.map(value => <option key={value} value={value}>{value}</option>)}</select></label>
    </div>
  </div>;
});

interface ObjectRowProps {
  item: BucketObject;
  bucket: string;
  directory: string;
  writable: boolean;
  onOpen: (prefix: string) => void;
  onDelete: (item: BucketObject) => void;
  onError: (err: unknown) => void;
}

const ObjectRow = memo(function ObjectRow({ item, bucket, directory, writable, onOpen, onDelete, onError }: ObjectRowProps) {
  const [downloading, setDownloading] = useState(false);
  const name = item.key.startsWith(directory) ? item.key.slice(directory.length) : item.key;

  async function download() {
    setDownloading(true);
    try {
      const result = await objectAction<{ url: string }>({ action: 'download', bucket, key: item.key });
      const link = document.createElement('a');
      link.href = result.url; link.rel = 'noopener noreferrer'; link.target = '_blank';
      link.click();
    } catch (err) {
      onError(err);
    } finally {
      setDownloading(false);
    }
  }

  return <tr className="border-t" style={rowStyle} data-key={item.key}>
    <td className="max-w-96 break-all p-2">{item.folder
      ? <button type="button" data-slot="button" className={folderClass} title={item.key} onClick={() => onOpen(item.key)}>{name.replace(/\/$/, '')}</button>
      : <span className="font-mono text-xs" title={item.key}>{name}</span>}</td>
    <td className="whitespace-nowrap p-2">{item.folder ? 'Folder' : formatBinaryBytes(item.size)}</td>
    <td className="p-2">{item.folder ? '—' : formatTime(item.modified)}</td>
    <td className="p-2">{!item.folder && <div className="flex gap-2">
      <button type="button" data-slot="button" className={downloadClass} disabled={downloading} onClick={() => void download()}>{downloading ? 'Preparing…' : 'Download'}</button>
      {writable && <button type="button" data-slot="button" className={deleteClass} onClick={() => onDelete(item)}>Delete</button>}
    </div>}</td>
  </tr>;
});
