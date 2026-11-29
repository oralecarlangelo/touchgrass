import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { pruneImages } from '@/lib/api.ts';
import { formatBytes } from '@/lib/format.ts';
import { useImageAction, type ImageDialogProps } from './use-image-action.ts';

export const leftoverExplanation = 'Leftovers are old image layers no longer named by anything.';

export default function PruneLeftoverDialog({
  count,
  bytes,
  open,
  onOpenChange,
  onDone,
  onUnauthorized,
}: ImageDialogProps & { count: number; bytes: number }) {
  const action = useImageAction(onUnauthorized);

  async function confirm(): Promise<void> {
    let message = '';
    const ok = await action.run(async () => {
      const result = await pruneImages();
      message = `Cleared ${result.deleted} leftover${result.deleted === 1 ? '' : 's'}, freeing ${formatBytes(result.reclaimed_bytes)}.`;
    });
    if (ok) onDone(message);
  }

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!next) action.setError(null); onOpenChange(next); }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Clear leftovers?</DialogTitle>
          <DialogDescription>
            {leftoverExplanation} This removes {count} leftover{count === 1 ? '' : 's'} (about {formatBytes(bytes)};
            the space actually freed may be less because images share parts). Named images are not touched.
            This can&apos;t be undone.
          </DialogDescription>
        </DialogHeader>
        {action.error !== null && (
          <Alert variant="destructive">
            <AlertDescription>{action.error}</AlertDescription>
          </Alert>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button variant="destructive" disabled={action.busy} onClick={() => void confirm()}>
            {action.busy ? 'Clearing…' : 'Clear leftovers'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
