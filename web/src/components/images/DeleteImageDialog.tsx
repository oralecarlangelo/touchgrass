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
import { ApiError, deleteImage, type ImageView } from '@/lib/api.ts';
import { formatBinaryBytes } from '@/lib/format.ts';
import { closeAutoFocus, imageLabel, useImageAction, type ImageDialogProps } from './use-image-action.ts';

export default function DeleteImageDialog({
  image,
  open,
  onOpenChange,
  onDone,
  onUnauthorized,
  returnFocus,
}: ImageDialogProps & { image: ImageView | null }) {
  const action = useImageAction(onUnauthorized);
  const name = image === null ? '' : imageLabel(image.repo_tags, image.id);

  async function confirm(): Promise<void> {
    if (image === null) return;
    let message = `Deleted ${name}.`;
    const ok = await action.run(async () => {
      try {
        await deleteImage(image.id);
      } catch (err) {
        if (!(err instanceof ApiError && err.status === 404 && err.code === 'not_found')) throw err;
        message = `${name} was already gone.`;
      }
    });
    if (ok) onDone(message);
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => { if (!next) action.setError(null); onOpenChange(next); }}
    >
      <DialogContent onCloseAutoFocus={closeAutoFocus(returnFocus)}>
        <DialogHeader>
          <DialogTitle>Delete this image?</DialogTitle>
          <DialogDescription>
            <span className="font-mono break-all">{name}</span>
            {image !== null && <> will be removed from this server, freeing up to {formatBinaryBytes(image.size_bytes)}.</>}
            {' '}This can&apos;t be undone.
          </DialogDescription>
        </DialogHeader>
        {image !== null && image.repo_tags.length > 1 && (
          <p className="text-sm text-muted-foreground">
            Its other {image.repo_tags.length - 1} name{image.repo_tags.length === 2 ? '' : 's'} will go too.
          </p>
        )}
        {action.error !== null && (
          <Alert variant="destructive" role="alert">
            <AlertDescription>{action.error}</AlertDescription>
          </Alert>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button variant="destructive" disabled={action.busy || image === null} onClick={() => void confirm()}>
            {action.busy ? 'Deleting…' : 'Delete image'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
