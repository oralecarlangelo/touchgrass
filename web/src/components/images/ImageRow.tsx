import { memo, useRef } from 'react';
import { Info, Lock, MoreHorizontal } from 'lucide-react';

import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { TableCell, TableRow } from '@/components/ui/table';
import type { ImageView } from '@/lib/api.ts';
import { formatBinaryBytes, formatTime, timeAgo } from '@/lib/format.ts';
import CopyButton from './CopyButton.tsx';
import { shortTag, splitImageName } from './image-name.ts';
import { onlyNameReason } from './RemoveTagDialog.tsx';

export type ImageActionKind = 'details' | 'delete' | 'add-tag' | 'remove-tag';

export type ImageActionHandler = (kind: ImageActionKind, image: ImageView, trigger: HTMLElement | null) => void;

export function inUseReason(containers: number): string {
  const count = Math.max(1, containers);
  return `Used by ${count} container${count === 1 ? '' : 's'} — stop and remove them first`;
}

function StatusBadge({ image }: { image: ImageView }) {
  if (image.in_use) {
    return (
      <Badge variant="default" title={inUseReason(image.containers)}>
        <Lock className="size-3" aria-hidden /> In use
      </Badge>
    );
  }
  if (image.dangling) return <Badge variant="secondary" title="An old image layer no longer named by anything">Leftover</Badge>;
  return <Badge variant="outline">Not used</Badge>;
}

function ImageName({ image }: { image: ImageView }) {
  const first = image.repo_tags[0];
  if (first === undefined) {
    return <span className="text-muted-foreground text-sm">No name</span>;
  }
  const { repository, tag } = splitImageName(first);
  const short = shortTag(tag);
  const extra = image.repo_tags.length - 1;

  return (
    <div className="min-w-0">
      <div className="truncate text-sm font-medium" title={repository}>{repository}</div>
      <div className="flex items-center gap-1 text-xs text-muted-foreground">
        {tag !== '' && (
          <>
            <span className="font-mono" title={tag}>{short}</span>
            <CopyButton value={first} label={`Copy ${first}`} />
          </>
        )}
        {extra > 0 && (
          <span title={image.repo_tags.slice(1).join('\n')}>+{extra} more</span>
        )}
      </div>
    </div>
  );
}

function ImageRow({
  image,
  isAdmin,
  onAction,
}: {
  image: ImageView;
  isAdmin: boolean;
  onAction: ImageActionHandler;
}) {
  const trigger = useRef<HTMLButtonElement>(null);
  const detailsButton = useRef<HTMLButtonElement>(null);
  const tagCount = image.repo_tags.length;
  const removeReason = tagCount === 0 ? 'This image has no names.' : tagCount === 1 ? onlyNameReason : null;

  return (
    <TableRow>
      <TableCell className="max-w-[28rem]">
        <div className="flex items-start gap-1">
          <ImageName image={image} />
          <Button
            ref={detailsButton}
            type="button"
            variant="ghost"
            size="icon"
            className="ml-auto size-6 shrink-0"
            aria-label={`Show details for ${image.repo_tags[0] ?? 'this image'}`}
            title="Show details"
            onClick={() => onAction('details', image, detailsButton.current)}
          >
            <Info className="size-3" aria-hidden />
          </Button>
        </div>
      </TableCell>
      <TableCell><StatusBadge image={image} /></TableCell>
      <TableCell className="text-right font-mono tabular-nums">{formatBinaryBytes(image.size_bytes)}</TableCell>
      <TableCell className="text-right font-mono tabular-nums">{image.containers}</TableCell>
      <TableCell className="text-muted-foreground text-xs whitespace-nowrap">
        <time dateTime={image.created_at} title={formatTime(image.created_at)}>{timeAgo(image.created_at)}</time>
      </TableCell>
      {isAdmin && (
        <TableCell className="text-right">
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                ref={trigger}
                variant="ghost"
                size="icon"
                className="size-8"
                aria-label={`Actions for ${image.repo_tags[0] ?? 'this image'}`}
              >
                <MoreHorizontal className="size-4" aria-hidden />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-64">
              <DropdownMenuItem onSelect={() => onAction('details', image, trigger.current)}>Show details</DropdownMenuItem>
              <DropdownMenuItem onSelect={() => onAction('add-tag', image, trigger.current)}>Add a name…</DropdownMenuItem>
              <DropdownMenuItem
                disabled={removeReason !== null}
                onSelect={() => onAction('remove-tag', image, trigger.current)}
              >
                <span className="flex flex-col">
                  <span>Remove a name…</span>
                  {removeReason !== null && <span className="text-xs text-muted-foreground">{removeReason}</span>}
                </span>
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                variant="destructive"
                disabled={image.in_use}
                onSelect={() => onAction('delete', image, trigger.current)}
              >
                <span className="flex flex-col">
                  <span>Delete image…</span>
                  {image.in_use && <span className="text-xs text-muted-foreground">{inUseReason(image.containers)}</span>}
                </span>
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </TableCell>
      )}
    </TableRow>
  );
}

export default memo(ImageRow);
