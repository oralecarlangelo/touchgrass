import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { discoverBuckets, saveStorageConnection, type BucketConnection } from '@/lib/api';

interface SetupFormProps {
  canCancel: boolean;
  onSaved: (connection: BucketConnection) => void;
  onCancel: () => void;
  onError: (err: unknown) => void;
}

// SetupForm owns the connection fields so typing here never touches the file list.
export function SetupForm({ canCancel, onSaved, onCancel, onError }: SetupFormProps) {
  const [endpoint, setEndpoint] = useState('http://127.0.0.1:9000');
  const [region, setRegion] = useState('us-east-1');
  const [accessKey, setAccessKey] = useState('');
  const [secretKey, setSecretKey] = useState('');
  const [discovered, setDiscovered] = useState<string[]>([]);
  const [discoveryComplete, setDiscoveryComplete] = useState(false);
  const [selectedBuckets, setSelectedBuckets] = useState<string[]>([]);
  const [writable, setWritable] = useState(false);
  const [busy, setBusy] = useState(false);

  function resetDiscovery() { setDiscovered([]); setDiscoveryComplete(false); }

  async function submit() {
    setBusy(true);
    try {
      if (!discoveryComplete) {
        const result = await discoverBuckets({ endpoint, region, access_key: accessKey, secret_key: secretKey });
        setDiscovered(result.buckets); setSelectedBuckets(result.buckets); setDiscoveryComplete(true);
        return;
      }
      const value = await saveStorageConnection({ endpoint, region, access_key: accessKey, secret_key: secretKey, buckets: selectedBuckets, writable });
      setSecretKey(''); setDiscoveryComplete(false);
      onSaved(value);
    } catch (err) {
      onError(err);
    } finally {
      setBusy(false);
    }
  }

  return <form className="space-y-4" onSubmit={event => { event.preventDefault(); void submit(); }}>
    <div><p className="font-medium">Connect MinIO or S3-compatible storage</p><p className="text-muted-foreground text-sm">Credentials stay on this server and are never returned after setup. Use the S3 API address reachable by Touch Grass—for a host-installed MinIO this is usually http://127.0.0.1:9000. Object transfers remain authenticated through Touch Grass.</p></div>
    <div className="grid gap-3 md:grid-cols-2">
      <label className="text-sm">S3 API endpoint<Input value={endpoint} onChange={event => { setEndpoint(event.target.value); resetDiscovery(); }} placeholder="http://127.0.0.1:9000" required /></label>
      <label className="text-sm">Region<Input value={region} onChange={event => setRegion(event.target.value)} placeholder="us-east-1" /></label>
      <label className="text-sm">Access key<Input autoComplete="username" value={accessKey} onChange={event => { setAccessKey(event.target.value); resetDiscovery(); }} required /></label>
      <label className="text-sm">Secret key<Input type="password" autoComplete="new-password" value={secretKey} onChange={event => { setSecretKey(event.target.value); resetDiscovery(); }} required /></label>
    </div>
    {discoveryComplete && discovered.length === 0 && <p role="status" className="text-muted-foreground text-sm">Connection succeeded, but these credentials cannot list any buckets. Grant bucket-list access or use credentials scoped to the buckets you want to manage.</p>}
    {discovered.length > 0 && <fieldset className="space-y-2"><legend className="font-medium">Allowed buckets</legend><p className="text-muted-foreground text-xs">Select only the buckets Touch Grass may browse.</p>
      {discovered.map(name => <label className="flex items-center gap-2 text-sm" key={name}><input type="checkbox" checked={selectedBuckets.includes(name)} onChange={event => setSelectedBuckets(value => event.target.checked ? [...value, name] : value.filter(item => item !== name))} />{name}</label>)}
      <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={writable} onChange={event => setWritable(event.target.checked)} />Allow uploads, folders, and deletes</label>
    </fieldset>}
    <div className="flex gap-2">
      <Button disabled={busy || !endpoint || !accessKey || !secretKey || (discoveryComplete && selectedBuckets.length === 0)}>{busy ? 'Checking…' : !discoveryComplete ? 'Discover buckets' : 'Save connection'}</Button>
      {(discoveryComplete || canCancel) && <Button type="button" variant="outline" disabled={busy} onClick={() => { setSecretKey(''); setAccessKey(''); resetDiscovery(); if (canCancel) onCancel(); }}>Cancel</Button>}
    </div>
  </form>;
}
