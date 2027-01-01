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
import { formatBinaryBytes } from '@/lib/format.ts';
import { closeAutoFocus, useImageAction, type ImageDialogProps } from './use-image-action.ts';

export const leftoverExplanation = 'Review unused, untagged images.';

export default function PruneLeftoverDialog({
  count,
  bytes,
  open,
  onOpenChange,
  onDone,
  onUnauthorized,
  returnFocus,
}: ImageDialogProps & { count: number; bytes: number }) {
  const action = useImageAction(onUnauthorized);

  async function confirm(): Promise<void> {
    let message = '';
    const ok = await action.run(async () => {
      const result = await pruneImages();
      message = `Cleared ${result.deleted} leftover${result.deleted === 1 ? '' : 's'}, freeing ${formatBinaryBytes(result.reclaimed_bytes)}.`;
    });
    if (ok) onDone(message);
  }

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!next) action.setError(null); onOpenChange(next); }}>
      <DialogContent onCloseAutoFocus={closeAutoFocus(returnFocus)}>
        <DialogHeader>
          <DialogTitle>Clear leftovers?</DialogTitle>
          <DialogDescription>
            Docker will remove unused, untagged images. This can&apos;t be undone.
          </DialogDescription>
          <div className="grid grid-cols-2 gap-3 rounded-lg bg-muted p-3 text-left text-xs text-muted-foreground">
            <div>Last count<strong className="block text-lg text-foreground">{count} {count === 1 ? 'image' : 'images'}</strong></div>
            <div>Logical size<strong className="block text-lg text-foreground">{formatBinaryBytes(bytes)}</strong></div>
          </div>
          <p className="text-sm text-muted-foreground">
            Docker rechecks images at cleanup. Shared layers can reduce the space freed.
          </p>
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
