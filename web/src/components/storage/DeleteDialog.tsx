import { useState } from 'react';
import { toast } from 'sonner';

import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { objectAction, type BucketObject } from '@/lib/api';

interface DeleteDialogProps {
  bucket: string;
  item: BucketObject | null;
  onClose: () => void;
  onDeleted: () => void;
  onError: (err: unknown) => void;
}

// DeleteDialog keeps the typed confirmation to itself, so typing it re-renders
// only the dialog. The server checks the confirmation again.
export function DeleteDialog({ bucket, item, onClose, onDeleted, onError }: DeleteDialogProps) {
  return <Dialog open={item !== null} onOpenChange={open => { if (!open) onClose(); }}>
    {item && <DeleteDialogBody key={item.key} bucket={bucket} item={item} onClose={onClose} onDeleted={onDeleted} onError={onError} />}
  </Dialog>;
}

function DeleteDialogBody({ bucket, item, onClose, onDeleted, onError }: DeleteDialogProps & { item: BucketObject }) {
  const [confirmation, setConfirmation] = useState('');
  const [busy, setBusy] = useState(false);

  async function remove() {
    setBusy(true);
    try {
      await objectAction({ action: 'delete', bucket, key: item.key, confirmation });
      toast.success('File deleted.');
      onDeleted();
    } catch (err) {
      onError(err);
    } finally {
      setBusy(false);
    }
  }

  return <DialogContent onEscapeKeyDown={event => { if (busy) event.preventDefault(); }} onPointerDownOutside={event => { if (busy) event.preventDefault(); }}>
    <DialogHeader>
      <DialogTitle>Delete this file?</DialogTitle>
      <DialogDescription>This deletes only this file in {bucket}. Links to it from other apps may stop working. Without versioning this cannot be undone; with versioning, older copies may remain and still use disk space. Type the full name to confirm: <span className="font-mono break-all">{item.key}</span></DialogDescription>
    </DialogHeader>
    <Input aria-label="Type the file name to confirm" value={confirmation} onChange={event => setConfirmation(event.target.value)} disabled={busy} autoComplete="off" />
    <DialogFooter>
      <Button variant="outline" disabled={busy} onClick={onClose}>Cancel</Button>
      <Button variant="destructive" disabled={busy || confirmation !== item.key} onClick={() => void remove()}>{busy ? 'Deleting…' : 'Delete file'}</Button>
    </DialogFooter>
  </DialogContent>;
}
