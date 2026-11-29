import { useState, type FormEvent } from 'react';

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
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { addImageTag, type ImageView } from '@/lib/api.ts';
import { checkTagName, splitImageName } from './image-name.ts';
import { closeAutoFocus, imageLabel, useImageAction, type ImageDialogProps } from './use-image-action.ts';

function initialValue(image: ImageView | null): string {
  const first = image?.repo_tags[0];
  return first === undefined ? '' : `${splitImageName(first).repository}:`;
}

export default function AddTagDialog(props: ImageDialogProps & { image: ImageView | null }) {
  // A fresh form per image keeps the prefilled name in step with the row.
  return <AddTagForm key={`${props.image?.id ?? ''}-${String(props.open)}`} {...props} />;
}

function AddTagForm({
  image,
  open,
  onOpenChange,
  onDone,
  onUnauthorized,
  returnFocus,
}: ImageDialogProps & { image: ImageView | null }) {
  const action = useImageAction(onUnauthorized);
  const [value, setValue] = useState(() => initialValue(image));
  const [checked, setChecked] = useState(false);
  const problem = checkTagName(value);

  async function submit(event: FormEvent): Promise<void> {
    event.preventDefault();
    setChecked(true);
    if (image === null || problem !== null) return;
    const tag = value.trim();
    const ok = await action.run(() => addImageTag(image.id, tag));
    if (ok) onDone(`Added the name ${tag}.`);
  }

  const shownProblem = checked ? problem : null;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent onCloseAutoFocus={closeAutoFocus(returnFocus)}>
        <form onSubmit={(event) => void submit(event)} className="space-y-4" noValidate>
          <DialogHeader>
            <DialogTitle>Add a name</DialogTitle>
            <DialogDescription>
              Give {image === null ? 'this image' : <span className="font-mono break-all">{imageLabel(image.repo_tags, image.id)}</span>} another
              name. The image itself does not change.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-2">
            <Label htmlFor="image-new-tag">New name</Label>
            <Input
              id="image-new-tag"
              value={value}
              autoFocus
              spellCheck={false}
              autoComplete="off"
              placeholder="my-app:v2"
              aria-invalid={shownProblem !== null}
              aria-describedby="image-new-tag-help"
              onChange={(event) => setValue(event.target.value)}
            />
            <p id="image-new-tag-help" className={shownProblem === null ? 'text-xs text-muted-foreground' : 'text-xs text-destructive'}>
              {shownProblem ?? 'Write it as name:label, for example my-app:v2.'}
            </p>
          </div>
          {action.error !== null && (
            <Alert variant="destructive">
              <AlertDescription>{action.error}</AlertDescription>
            </Alert>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" disabled={action.busy || image === null}>
              {action.busy ? 'Adding…' : 'Add name'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
