import { CircleDashed, Layers, Lock, Tags } from 'lucide-react';

import { Skeleton } from '@/components/ui/skeleton';
import type { ImageSummary } from '@/lib/api.ts';
import { formatBinaryBytes } from '@/lib/format.ts';

export default function ImageSummaryCards({ summary, hasSample }: { summary: ImageSummary | null; hasSample: boolean }) {
  if (!summary) return <Skeleton className="h-12 w-full" />;
  if (!hasSample) return null;

  const rows = [
    { label: 'Images', icon: Layers, count: summary.count, hint: 'Logical size', bytes: summary.size_bytes },
    { label: 'In use', icon: Lock, count: summary.in_use_count },
    { label: 'Unused', icon: Tags, count: summary.unused_count, hint: 'incl. leftovers' },
    { label: 'Leftovers', icon: CircleDashed, count: summary.dangling_count, hint: 'Estimated', bytes: summary.dangling_bytes },
  ];

  return (
    <dl className="grid grid-cols-2 gap-x-3 gap-y-4 border-b pb-4 sm:grid-cols-4">
      {rows.map(({ label, icon: Icon, count, hint, bytes }) => (
        <div key={label} className="min-w-0">
          <dt className="flex items-center gap-1.5 text-xs text-muted-foreground"><Icon className="size-3.5" aria-hidden />{label}</dt>
          <dd className="mt-1 flex flex-wrap items-baseline gap-x-2 tabular-nums">
            <span className="text-lg font-semibold">{count.toLocaleString()}</span>
            {bytes === undefined && hint && <span className="text-xs text-muted-foreground">{hint}</span>}
            {bytes !== undefined && (
              <span className="text-xs text-muted-foreground" title="Image layers may be shared">
                <span className="sr-only">{hint} </span>≈ {formatBinaryBytes(bytes)}
              </span>
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}
