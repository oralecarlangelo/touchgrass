import { ChevronDown, Gauge, ShieldCheck } from 'lucide-react';

import { Card } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import type { StorageCleanup } from '@/lib/api';
import { formatBinaryBytes } from '@/lib/format';

export default function CacheUsage({ data, pending }: { data?: StorageCleanup | null; pending: boolean }) {
  const percent = data && data.cache_budget_bytes > 0 ? data.cache_bytes / data.cache_budget_bytes * 100 : null;
  return (
    <Card className="min-w-0 gap-3 px-4">
      <h2 className="flex items-center gap-2 font-semibold"><Gauge className="size-4 text-chart-3" aria-hidden />Build cache</h2>
      {pending ? <Skeleton className="h-20" /> : !data ? (
        <p className="text-muted-foreground">Cleanup preview unavailable</p>
      ) : (
        <>
          <div className="flex flex-wrap items-baseline gap-x-1.5 tabular-nums">
            <strong className="text-xl font-semibold">{formatBinaryBytes(data.cache_bytes)}</strong>
            {percent != null && (
              <>
                <span className="text-xs text-muted-foreground">/ {formatBinaryBytes(data.cache_budget_bytes)}</span>
                <span className={`ml-auto text-xs font-medium ${percent >= 100 ? 'text-destructive' : ''}`}>{Math.round(percent)}%</span>
              </>
            )}
          </div>
          {percent != null && (
            <div className="h-2.5 overflow-hidden rounded-full bg-muted" aria-label="Build cache budget used"
              role="meter" aria-valuenow={Math.min(100, percent)} aria-valuemin={0} aria-valuemax={100} aria-valuetext={`${Math.round(percent)}%`}>
              <div className={`h-full rounded-full ${percent >= 100 ? 'bg-chart-4' : 'bg-chart-1'}`} style={{ width: `${Math.min(100, percent)}%` }} />
            </div>
          )}
          <dl className="space-y-1.5 text-xs tabular-nums">
            <div className="flex justify-between gap-2"><dt>Idle cache · 24h+ ({data.cache_review_count})</dt><dd>≈ {formatBinaryBytes(data.cache_review_bytes)}</dd></div>
            <div className="flex justify-between gap-2"><dt>Untagged · unique ({data.dangling_images})</dt><dd>≈ {formatBinaryBytes(data.dangling_bytes)}</dd></div>
            <div className="flex items-center justify-between gap-2"><dt className="flex items-center gap-1.5"><ShieldCheck className="size-3.5 text-chart-2" aria-hidden />Excluded images</dt><dd>{data.protected_images}</dd></div>
          </dl>
          {data.unknown_sizes > 0 && <p className="text-xs text-muted-foreground">Partial · {data.unknown_sizes} unknown sizes</p>}
          <details className="group mt-auto border-t pt-2 text-xs">
            <summary className="flex cursor-pointer list-none items-center gap-1 font-medium">
              Estimate details<ChevronDown className="ml-auto size-4 group-open:rotate-180" aria-hidden />
            </summary>
            <p className="pt-2 text-muted-foreground">Preview only. Idle cache excludes shared records and recent use (24h). Untagged sizes exclude shared layers. The image list shows logical sizes.</p>
          </details>
        </>
      )}
    </Card>
  );
}
