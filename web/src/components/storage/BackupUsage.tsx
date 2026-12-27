import { AlertTriangle, Archive, DatabaseBackup } from 'lucide-react';

import { Badge } from '@/components/ui/badge';
import { Card } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import type { BackupStorage } from '@/lib/api';
import { formatBinaryBytes, formatTime, timeAgo } from '@/lib/format';

export default function BackupUsage({ data, pending }: { data?: BackupStorage; pending: boolean }) {
  const total = data ? data.raw_bytes + data.archive_bytes : 0;
  return (
    <Card className="min-w-0 gap-3 px-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="flex items-center gap-2 font-semibold"><DatabaseBackup className="size-4 text-chart-2" aria-hidden />SQLite backups</h2>
        {data?.available && data.latest_at && (
          <time className="text-xs text-muted-foreground" dateTime={data.latest_at} title={formatTime(data.latest_at)}>
            Latest {timeAgo(data.latest_at)}
          </time>
        )}
      </div>
      {pending ? <Skeleton className="h-20" /> : !data?.available ? (
        <p className="text-sm text-muted-foreground">Backup data unavailable</p>
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-x-2 tabular-nums">
            <strong className="text-xl font-semibold">{formatBinaryBytes(total)}</strong>
            <span className="text-xs text-muted-foreground">{data.raw_count + data.archive_count} copies</span>
          </div>
          {total > 0 && (
            <div className="flex h-2.5 overflow-hidden rounded-full bg-chart-1" aria-hidden>
              <div className="bg-chart-2" style={{ width: `${data.raw_bytes / total * 100}%` }} />
            </div>
          )}
          <dl className="grid grid-cols-2 gap-3 text-xs">
            <div>
              <dt className="flex items-center gap-1.5 text-muted-foreground"><span className="size-2 rounded-full bg-chart-2" />Raw ({data.raw_count})</dt>
              <dd className="mt-1 text-sm font-medium tabular-nums">{formatBinaryBytes(data.raw_bytes)}</dd>
            </div>
            <div>
              <dt className="flex items-center gap-1.5 text-muted-foreground"><span className="size-2 rounded-full bg-chart-1" />Archived ({data.archive_count})</dt>
              <dd className="mt-1 text-sm font-medium tabular-nums">{formatBinaryBytes(data.archive_bytes)}</dd>
            </div>
          </dl>
          <div className="mt-auto flex flex-wrap items-center gap-2 border-t pt-2 text-xs text-muted-foreground">
            <Archive className="size-3.5" aria-hidden />
            Built-in compression {data.compression_enabled ? 'on' : 'off'}
            {data.compression_enabled && <span>· Keep {data.keep_raw} raw</span>}
            {data.over_retention > 0 && (
              <Badge variant="outline" className="text-amber-800 dark:text-amber-300" title="Archives above retention are kept for review">
                <AlertTriangle aria-hidden />{data.over_retention} over retention
              </Badge>
            )}
          </div>
        </>
      )}
    </Card>
  );
}
