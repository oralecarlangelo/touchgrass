import { ChevronLeft, ChevronRight } from 'lucide-react';

import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { perPageChoices } from './image-query.ts';

export function showingText(page: number, perPage: number, total: number): string {
  if (total === 0) return 'No images to show';
  const first = (page - 1) * perPage + 1;
  const last = Math.min(total, page * perPage);
  return `Showing ${first}–${last} of ${total}`;
}

export default function ImagesPager({
  page,
  perPage,
  total,
  onPage,
  onPerPage,
}: {
  page: number;
  perPage: number;
  total: number;
  onPage: (page: number) => void;
  onPerPage: (perPage: number) => void;
}) {
  const pages = Math.max(1, Math.ceil(total / perPage));
  return (
    <nav aria-label="Image pages" className="flex flex-wrap items-center justify-between gap-3 pt-3 text-sm">
      <p className="text-muted-foreground" aria-live="polite">{showingText(page, perPage, total)}</p>
      <div className="flex flex-wrap items-center gap-2">
        <Label htmlFor="image-per-page" className="text-muted-foreground font-normal">Rows per page</Label>
        <Select value={String(perPage)} onValueChange={(value) => onPerPage(Number(value))}>
          <SelectTrigger id="image-per-page" size="sm" className="w-20">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {perPageChoices.map((choice) => (
              <SelectItem key={choice} value={String(choice)}>{choice}</SelectItem>
            ))}
          </SelectContent>
        </Select>
        <span className="text-muted-foreground px-2">Page {Math.min(page, pages)} of {pages}</span>
        <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => onPage(page - 1)}>
          <ChevronLeft aria-hidden /> Previous
        </Button>
        <Button variant="outline" size="sm" disabled={page >= pages} onClick={() => onPage(page + 1)}>
          Next <ChevronRight aria-hidden />
        </Button>
      </div>
    </nav>
  );
}
