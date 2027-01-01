import { useEffect, useRef, useState } from 'react';
import { Search } from 'lucide-react';

import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import type { ImageStatus } from '@/lib/api.ts';

export const searchDelayMs = 250;

export const statusLabels: Record<ImageStatus, string> = {
  all: 'All',
  in_use: 'In use',
  unused: 'Not used',
  dangling: 'Leftover',
};

// The search box answers each keystroke at once and tells the page
// after a short pause, so typing does not send a request per letter.
function SearchBox({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  const [draft, setDraft] = useState(value);
  const timer = useRef<number | null>(null);
  const changeRef = useRef(onChange);
  changeRef.current = onChange;

  // Follow the address bar when it changes elsewhere (back, forward).
  useEffect(() => {
    if (timer.current === null) setDraft(value);
  }, [value]);

  useEffect(() => () => { if (timer.current !== null) window.clearTimeout(timer.current); }, []);

  function update(next: string): void {
    setDraft(next);
    if (timer.current !== null) window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => {
      timer.current = null;
      changeRef.current(next.trim());
    }, searchDelayMs);
  }

  return (
    <div className="relative w-full sm:w-72">
      <Label htmlFor="image-search" className="sr-only">Search images by name</Label>
      <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
      <Input
        id="image-search"
        type="search"
        value={draft}
        placeholder="Search by name"
        className="pl-8"
        onChange={(event) => update(event.target.value)}
      />
    </div>
  );
}

export default function ImagesToolbar({
  search,
  status,
  onSearch,
  onStatus,
}: {
  search: string;
  status: ImageStatus;
  onSearch: (value: string) => void;
  onStatus: (value: ImageStatus) => void;
}) {
  return (
    <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <SearchBox value={search} onChange={onSearch} />
      <Tabs value={status} onValueChange={(value) => onStatus(value as ImageStatus)}>
        <TabsList className="w-full sm:w-fit" aria-label="Show images">
          {(Object.keys(statusLabels) as ImageStatus[]).map((key) => (
            <TabsTrigger className="px-1 text-xs sm:px-1.5 sm:text-sm" key={key} value={key}>{statusLabels[key]}</TabsTrigger>
          ))}
        </TabsList>
      </Tabs>
    </div>
  );
}
