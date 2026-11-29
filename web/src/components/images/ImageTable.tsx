import { ArrowDown, ArrowUp, ArrowUpDown } from 'lucide-react';

import {
  Table,
  TableBody,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import type { ImageOrder, ImageSort, ImageView } from '@/lib/api.ts';
import ImageRow, { type ImageActionHandler } from './ImageRow.tsx';

function SortHeader({
  label,
  column,
  sort,
  order,
  onSort,
  alignRight = false,
}: {
  label: string;
  column: ImageSort;
  sort: ImageSort;
  order: ImageOrder;
  onSort: (column: ImageSort) => void;
  alignRight?: boolean;
}) {
  const active = sort === column;
  const Icon = !active ? ArrowUpDown : order === 'asc' ? ArrowUp : ArrowDown;
  return (
    <TableHead
      className={alignRight ? 'text-right' : undefined}
      aria-sort={active ? (order === 'asc' ? 'ascending' : 'descending') : 'none'}
    >
      <button
        type="button"
        className={`inline-flex items-center gap-1 rounded-sm hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none ${alignRight ? 'flex-row-reverse' : ''}`}
        onClick={() => onSort(column)}
      >
        {label}
        <Icon className={`size-3 ${active ? '' : 'opacity-40'}`} aria-hidden />
        <span className="sr-only">{active ? `, sorted ${order === 'asc' ? 'low to high' : 'high to low'}` : ', select to sort'}</span>
      </button>
    </TableHead>
  );
}

export default function ImageTable({
  images,
  sort,
  order,
  onSort,
  isAdmin,
  onAction,
  busy,
}: {
  images: ImageView[];
  sort: ImageSort;
  order: ImageOrder;
  onSort: (column: ImageSort) => void;
  isAdmin: boolean;
  onAction: ImageActionHandler;
  busy: boolean;
}) {
  const header = { sort, order, onSort };
  return (
    <div className={`transition-opacity ${busy ? 'opacity-60' : ''}`} aria-busy={busy}>
      <Table>
        <TableHeader>
          <TableRow>
            <SortHeader label="Name" column="name" {...header} />
            <TableHead>Status</TableHead>
            <SortHeader label="Size" column="size" alignRight {...header} />
            <SortHeader label="Containers" column="containers" alignRight {...header} />
            <SortHeader label="Created" column="created" {...header} />
            {isAdmin && <TableHead className="text-right"><span className="sr-only">Actions</span></TableHead>}
          </TableRow>
        </TableHeader>
        <TableBody>
          {images.map((image) => (
            <ImageRow key={image.id} image={image} isAdmin={isAdmin} onAction={onAction} />
          ))}
        </TableBody>
      </Table>
    </div>
  );
}
