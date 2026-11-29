import { useState } from 'react';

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
import { removeImageTag, type ImageView } from '@/lib/api.ts';
import { closeAutoFocus, useImageAction, type ImageDialogProps } from './use-image-action.ts';

export const onlyNameReason = "This is the image's only name. Delete the image instead.";

export default function RemoveTagDialog(props: ImageDialogProps & { image: ImageView | null }) {
  return <RemoveTagForm key={`${props.image?.id ?? ''}-${String(props.open)}`} {...props} />;
}

function RemoveTagForm({
  image,
  open,
  onOpenChange,
  onDone,
  onUnauthorized,
  returnFocus,
}: ImageDialogProps & { image: ImageView | null }) {
  const action = useImageAction(onUnauthorized);
  const tags = image?.repo_tags ?? [];
  const [selected, setSelected] = useState<string>(tags.length > 1 ? '' : (tags[0] ?? ''));
  const onlyOne = tags.length <= 1;

  async function confirm(): Promise<void> {
    if (image === null || selected === '' || onlyOne) return;
    const ok = await action.run(() => removeImageTag(image.id, selected));
    if (ok) onDone(`Removed the name ${selected}.`);
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent onCloseAutoFocus={closeAutoFocus(returnFocus)}>
        <DialogHeader>
          <DialogTitle>Remove a name</DialogTitle>
          <DialogDescription>
            The image stays on the server; only the name you pick goes away.
          </DialogDescription>
        </DialogHeader>
        {onlyOne ? (
          <p className="text-sm">{onlyNameReason}</p>
        ) : (
          <fieldset className="space-y-2">
            <legend className="mb-2 text-sm font-medium">Which name?</legend>
            {tags.map((tag) => (
              <label key={tag} className="flex items-start gap-2 text-sm">
                <input
                  type="radio"
                  name="image-remove-tag"
                  value={tag}
                  checked={selected === tag}
                  onChange={() => setSelected(tag)}
                  className="mt-1"
                />
                <span className="font-mono text-xs break-all">{tag}</span>
              </label>
            ))}
          </fieldset>
        )}
        {action.error !== null && (
          <Alert variant="destructive">
            <AlertDescription>{action.error}</AlertDescription>
          </Alert>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button
            variant="destructive"
            disabled={action.busy || onlyOne || selected === ''}
            onClick={() => void confirm()}
          >
            {action.busy ? 'Removing…' : 'Remove name'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
