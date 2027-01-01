import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import type { PerformanceFilters } from '@/lib/api.ts';

// Picks the start of the comparison window. filters.compareStart is set only
// while the chosen time leaves room for a full window before the selected one.
export default function CompareWindow({ value, filters, onChange }: {
  value: string;
  filters: PerformanceFilters;
  onChange: (value: string) => void;
}) {
  const [draft, setDraft] = useState(value);
  const applied = filters.compareStart;
  const label = applied === undefined
    ? 'the period just before'
    : `the same length from ${new Date(applied).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' })}`;

  return (
    <details className="text-sm">
      <summary className="text-muted-foreground cursor-pointer">Compared with {label}</summary>
      <form
        className="mt-2 flex flex-wrap items-end gap-2"
        onSubmit={(event) => {
          event.preventDefault();
          onChange(draft);
        }}
      >
        <label className="text-muted-foreground space-y-1 text-xs">
          <span>Compare from (local time)</span>
          <Input type="datetime-local" value={draft} onChange={(event) => setDraft(event.target.value)} />
        </label>
        <Button type="submit" size="sm" variant="outline">Compare</Button>
        {value !== '' && (
          <Button type="button" size="sm" variant="ghost" onClick={() => {
            setDraft('');
            onChange('');
          }}>Clear</Button>
        )}
      </form>
      <p className="text-muted-foreground mt-2 text-xs">
        To check a release, start before it went live. The comparison uses the same length as the selected range.
      </p>
      {value !== '' && applied === undefined && (
        <p role="status" className="mt-2 text-xs">
          That time is too recent for this range, so the period just before is shown. Pick an earlier time or a shorter range.
        </p>
      )}
    </details>
  );
}
