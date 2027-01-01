import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import type { ImageView } from '@/lib/api.ts';
import { formatBinaryBytes, formatTime } from '@/lib/format.ts';
import CopyButton from './CopyButton.tsx';
import { closeAutoFocus } from './use-image-action.ts';

function Values({ title, values, empty }: { title: string; values: string[]; empty: string }) {
  return (
    <section className="space-y-1">
      <h3 className="text-sm font-medium">{title}</h3>
      {values.length === 0 ? (
        <p className="text-sm text-muted-foreground">{empty}</p>
      ) : (
        <ul className="space-y-1">
          {values.map((value) => (
            <li key={value} className="flex items-start gap-1">
              <span className="font-mono text-xs break-all">{value}</span>
              <CopyButton value={value} label={`Copy ${value}`} />
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

export default function ImageDetailsDialog({
  image,
  open,
  onOpenChange,
  returnFocus,
}: {
  image: ImageView | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  returnFocus?: () => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl" onCloseAutoFocus={closeAutoFocus(returnFocus)}>
        <DialogHeader>
          <DialogTitle>Image details</DialogTitle>
          <DialogDescription>
            {image === null ? '' : `${formatBinaryBytes(image.size_bytes)} · made ${formatTime(image.created_at)} · used by ${image.containers} container${image.containers === 1 ? '' : 's'}`}
          </DialogDescription>
        </DialogHeader>
        {image !== null && (
          <div className="space-y-4">
            <Values title="Names" values={image.repo_tags} empty="This image has no name." />
            <Values
              title="Fingerprints"
              values={image.repo_digests}
              empty="No fingerprints recorded."
            />
            <Values title="Image ID" values={[image.id]} empty="" />
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}
