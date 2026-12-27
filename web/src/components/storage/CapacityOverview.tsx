import { lazy, Suspense } from 'react';
import { Activity, AlertTriangle, ChartNoAxesCombined, CheckCircle2, CircleHelp, Clock3, OctagonPause } from 'lucide-react';

import { Badge } from '@/components/ui/badge';
import { Card } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import type { StorageCapacity, SystemSnapshot } from '@/lib/api';
import { formatBinaryBytes, formatTime, timeAgo } from '@/lib/format';

const SpaceTrend = lazy(() => import('./SpaceTrend'));

const states = {
  ok: { text: 'Within limits', icon: CheckCircle2, color: 'text-emerald-700 dark:text-emerald-300', ring: 'stroke-chart-2' },
  warning: { text: 'Low headroom', icon: AlertTriangle, color: 'text-amber-800 dark:text-amber-300', ring: 'stroke-chart-3' },
  blocked: { text: 'Below deploy limit', icon: OctagonPause, color: 'text-destructive', ring: 'stroke-chart-4' },
  stale: { text: 'Stale sample', icon: Clock3, color: 'text-muted-foreground', ring: 'stroke-chart-5' },
  unknown: { text: 'Unconfirmed', icon: CircleHelp, color: 'text-muted-foreground', ring: 'stroke-chart-5' },
};

function runway(hours: number) {
  if (hours < 1) return '<1h';
  return hours < 72 ? `${Math.floor(hours)}h` : `${(hours / 24).toFixed(1)}d`;
}

function signedBytes(bytes: number) {
  return (bytes > 0 ? '+' : bytes < 0 ? '−' : '') + formatBinaryBytes(Math.abs(bytes));
}

interface Props {
  data?: StorageCapacity;
  host: SystemSnapshot | null;
  pending: boolean;
  refreshFailed: boolean;
}

export default function CapacityOverview({ data, host, pending, refreshFailed }: Props) {
  const fallbackFree = host?.disk_total_bytes != null && host.disk_used_bytes != null
    ? host.disk_total_bytes - host.disk_used_bytes : null;
  const total = data ? data.total_bytes : host?.disk_total_bytes;
  const free = data ? data.free_bytes : fallbackFree;
  const used = free != null && total != null && total > 0 && free >= 0 && free <= total ? total - free : null;
  const percent = used != null && total ? used / total * 100 : null;
  const stale = refreshFailed || (data ? data.stale : (host?.host_freshness ?? host?.freshness)?.stale);
  const at = data ? data.sampled_at : (host?.host_freshness ?? host?.freshness)?.observed_at;
  const fallbackState = percent != null && percent >= 90 ? 'warning' : 'unknown';
  const status = stale ? 'stale' : percent == null || (data && !at) ? 'unknown' : data?.status ?? fallbackState;
  const { text, color, ring, icon: StatusIcon } = states[status];
  const floor = data?.floor_bytes;
  const delta = free != null && floor != null && used != null ? free - floor : null;
  const growth = data?.growth_bytes_per_day;
  const history = data?.history ?? [];
  const hasForecast = status !== 'stale' && status !== 'unknown';
  const waiting = pending && !data && !host;
  return (
    <Card className="grid items-stretch gap-0 py-0 lg:grid-cols-[minmax(19rem,2fr)_3fr]">
      <section aria-label="Host filesystem" className="flex min-w-0 flex-col gap-4 p-4 sm:p-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="flex min-w-0 items-center gap-2 font-semibold">
            <Activity className="size-4 shrink-0 text-chart-2" aria-hidden />
            <span className="truncate" title={host?.hostname}>{host?.hostname || 'Host filesystem'}</span>
          </h2>
          {!waiting && <Badge variant="outline" className={color}><StatusIcon aria-hidden />{text}</Badge>}
        </div>
        {waiting ? <Skeleton className="h-28" /> : percent == null || total == null || used == null || free == null ? (
          <p className="my-auto text-muted-foreground">Capacity unavailable</p>
        ) : (
          <div className="my-auto flex flex-wrap items-center gap-4 tabular-nums sm:gap-6">
            <div className="relative size-24 shrink-0 sm:size-28" role="img" aria-label={`Host disk ${percent.toFixed(1)}% used`}>
              <svg aria-hidden viewBox="0 0 100 100" className="size-full -rotate-90" fill="none" strokeWidth={9}>
                <circle cx={50} cy={50} r={44} className="stroke-muted" />
                <circle cx={50} cy={50} r={44} pathLength={100} className={ring} strokeDasharray={`${percent} 100`} />
              </svg>
              <div className="absolute inset-0 grid place-content-center text-center">
                <span className="text-lg font-semibold tracking-tight">{percent.toFixed(1)}%</span>
                <span className="text-xs text-muted-foreground">used</span>
              </div>
            </div>
            <div>
              <p className="text-xs text-muted-foreground">Available</p>
              <p className="text-2xl font-semibold tracking-tight sm:text-3xl">{formatBinaryBytes(free)}</p>
              <p className="mt-1 text-xs text-muted-foreground">{formatBinaryBytes(used)} of {formatBinaryBytes(total)} used</p>
            </div>
          </div>
        )}
        <div className="flex flex-wrap items-center justify-between gap-1 border-t pt-3 text-xs text-muted-foreground">
          {delta != null && <span className={color}>{formatBinaryBytes(Math.abs(delta))} {delta >= 0 ? 'above' : 'below'} limit</span>}
          {at && <time dateTime={at} title={formatTime(at)}>{timeAgo(at)}</time>}
        </div>
      </section>
      <section className="flex min-w-0 flex-col gap-3 border-t p-4 sm:p-5 lg:border-t-0 lg:border-l" aria-label="Free space history">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="flex items-center gap-2 font-semibold"><ChartNoAxesCombined className="size-4 text-chart-1" aria-hidden />Free space</h2>
          {floor != null && <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground"><span className="w-5 border-t-2 border-dashed border-chart-4" />Deploy limit {formatBinaryBytes(floor)}</span>}
        </div>
        {pending && !data ? <Skeleton className="h-32" /> : data && history.length > 1 ? (
          <Suspense fallback={<Skeleton className="h-32" />}><SpaceTrend data={data} /></Suspense>
        ) : (
          <div className="grid min-h-20 flex-1 place-content-center rounded-lg border border-dashed p-3 text-center text-xs text-muted-foreground">
            {data && data.sampled_at ? 'Collecting disk history' : 'No disk history available'}
          </div>
        )}
        <div className="flex flex-wrap justify-between gap-2 text-xs text-muted-foreground">
          <span>Usage growth <strong className="text-foreground">{growth == null || !hasForecast ? '—' : `${signedBytes(growth)}/day`}</strong></span>
          <span>Est. time to limit <strong className="text-foreground">{!hasForecast ? '—' : delta != null && delta <= 0 ? 'Reached' :
            data?.hours_to_floor != null ? runway(data.hours_to_floor) : growth != null && growth <= 0 ? 'Stable' : '—'}</strong></span>
        </div>
      </section>
    </Card>
  );
}
