import { memo, useState } from 'react';
import { toast } from 'sonner';

import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { objectAction } from '@/lib/api';

const maxUploadBytes = 100 * 1024 * 1024;

interface FilesToolbarProps {
  buckets: string[];
  bucket: string;
  prefix: string;
  directory: string;
  writable: boolean;
  loading: boolean;
  onBucket: (bucket: string) => void;
  onNavigate: (prefix: string) => void;
  onRefresh: () => void;
  onEditConnection: () => void;
  onChanged: () => void;
  onError: (err: unknown) => void;
}

// FilesToolbar holds the bucket picker, the "go to" box, upload and new
// folder. Each input keeps its own state so typing never re-renders the table.
export const FilesToolbar = memo(function FilesToolbar(props: FilesToolbarProps) {
  const { buckets, bucket, prefix, directory, writable, loading, onBucket, onNavigate, onRefresh, onEditConnection, onChanged, onError } = props;
  return <div className="space-y-3">
    <div className="flex flex-wrap items-center gap-3">
      <label className="text-sm">Storage bucket <select className="bg-background rounded border p-2" value={bucket} onChange={event => onBucket(event.target.value)} aria-label="Bucket">{buckets.map(name => <option key={name}>{name}</option>)}</select></label>
      <span className="text-muted-foreground text-sm">{writable ? 'You can upload and delete here' : 'View only'}</span>
      <Button variant="outline" disabled={loading} onClick={onRefresh}>Refresh</Button>
      <Button variant="outline" onClick={onEditConnection}>Edit connection</Button>
    </div>
    <GoToBox key={prefix} prefix={prefix} onNavigate={onNavigate} />
    {writable && <div className="flex flex-wrap items-center gap-3">
      <UploadButton bucket={bucket} directory={directory} onChanged={onChanged} onError={onError} />
      <NewFolderBox bucket={bucket} directory={directory} onChanged={onChanged} onError={onError} />
      <p className="text-muted-foreground w-full text-xs">New files go into {directory || 'the top level'} and get a unique name so nothing is overwritten.</p>
    </div>}
  </div>;
});

function GoToBox({ prefix, onNavigate }: { prefix: string; onNavigate: (prefix: string) => void }) {
  const [value, setValue] = useState(prefix);
  return <form className="flex gap-2" onSubmit={event => { event.preventDefault(); onNavigate(value.trim()); }}>
    <Input aria-label="Go to folder" placeholder="Folder or start of a name, e.g. media/images/" value={value} onChange={event => setValue(event.target.value)} />
    <Button>Go</Button>
  </form>;
}

function UploadButton({ bucket, directory, onChanged, onError }: { bucket: string; directory: string; onChanged: () => void; onError: (err: unknown) => void }) {
  const [busy, setBusy] = useState(false);
  async function upload(file: File) {
    setBusy(true);
    try {
      if (file.size === 0 || file.size > maxUploadBytes) throw new Error('Choose a file that is not empty and is at most 100 MB.');
      const query = new URLSearchParams({ bucket, prefix: directory, filename: file.name });
      const response = await fetch(`/api/storage/content?${query}`, { method: 'PUT', body: file, credentials: 'same-origin' });
      if (!response.ok) throw new Error(`The upload was refused (${response.status}).`);
      const result = await response.json() as { key: string };
      toast.success(`Uploaded ${result.key}`);
      onChanged();
    } catch (err) {
      onError(err);
    } finally {
      setBusy(false);
    }
  }
  return <label className="text-sm">{busy ? 'Uploading…' : 'Upload a file (up to 100 MB)'}<input aria-label="Upload file" type="file" className="ml-2 max-w-64 text-sm" disabled={busy} onChange={event => { const file = event.target.files?.[0]; if (file) void upload(file); event.target.value = ''; }} /></label>;
}

function NewFolderBox({ bucket, directory, onChanged, onError }: { bucket: string; directory: string; onChanged: () => void; onError: (err: unknown) => void }) {
  const [name, setName] = useState('');
  const [busy, setBusy] = useState(false);
  async function create() {
    setBusy(true);
    try {
      await objectAction({ action: 'folder', bucket, key: directory + name.replace(/\/+$/, '') + '/' });
      setName('');
      onChanged();
    } catch (err) {
      onError(err);
    } finally {
      setBusy(false);
    }
  }
  return <form className="flex gap-2" onSubmit={event => { event.preventDefault(); void create(); }}>
    <Input aria-label="New folder name" placeholder="New folder name" value={name} onChange={event => setName(event.target.value)} />
    <Button disabled={busy || !name.trim()}>{busy ? 'Creating…' : 'Create folder'}</Button>
  </form>;
}
