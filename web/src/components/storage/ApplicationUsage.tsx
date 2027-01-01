import { Boxes, ChevronDown } from 'lucide-react';

import { Card } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import type { StorageApplication } from '@/lib/api';
import { formatBinaryBytes } from '@/lib/format';

function size(app: StorageApplication, writableOnly: boolean) {
  return writableOnly ? app.writable_bytes : app.writable_bytes + app.volume_bytes;
}

function ProjectBar({ app, max, writableOnly }: { app: StorageApplication; max: number; writableOnly: boolean }) {
  const total = size(app, writableOnly);
  const label = app.unknown_sizes ? (total ? `≥ ${formatBinaryBytes(total)}` : 'Unknown') : formatBinaryBytes(total);
  return (
    <li>
      <div className="mb-1 flex justify-between gap-2 text-xs">
        <span className="truncate font-medium" title={app.name}>{app.name}</span>
        <span className="shrink-0 tabular-nums">{label}</span>
      </div>
      <div className="flex h-1.5 overflow-hidden rounded-full bg-muted" aria-hidden>
        <span className="bg-chart-1" style={{ width: `${app.writable_bytes / max * 100}%` }} />
        {!writableOnly && <span className="bg-chart-2" style={{ width: `${app.volume_bytes / max * 100}%` }} />}
      </div>
    </li>
  );
}

export default function ApplicationUsage({ apps, pending, writableOnly }: { apps?: StorageApplication[]; pending: boolean; writableOnly: boolean }) {
  const max = apps?.reduce((largest, app) => Math.max(largest, size(app, writableOnly)), 1) ?? 1;
  return (
    <Card className="min-w-0 gap-3 px-4">
      <h2 className="flex items-center gap-2 font-semibold">
        <Boxes className="size-4 text-chart-1" aria-hidden />By application
        {apps && <span className="ml-auto text-xs text-muted-foreground">{apps.length} projects</span>}
      </h2>
      {pending ? <Skeleton className="h-24" /> : !apps?.length ? (
        <p className="text-muted-foreground">{apps ? 'No assigned containers or volumes' : 'Project sizes unavailable'}</p>
      ) : (
        <>
          <ol className="space-y-3">
            {apps.slice(0, 4).map(app => <ProjectBar key={app.name} app={app} max={max} writableOnly={writableOnly} />)}
          </ol>
          <div className="mt-auto flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
            <span className="flex items-center gap-1.5"><span className="size-2 rounded-full bg-chart-1" />{writableOnly ? 'Writable layers only' : 'Writable layers'}</span>
            {!writableOnly && <span className="flex items-center gap-1.5"><span className="size-2 rounded-full bg-chart-2" />Volumes</span>}
          </div>
          <details className="group border-t pt-2">
            <summary className="flex cursor-pointer list-none items-center gap-1 text-xs font-medium">
              All project sizes<ChevronDown className="ml-auto size-4 group-open:rotate-180" aria-hidden />
            </summary>
            <div className="mt-2 max-h-64 space-y-2 overflow-auto text-xs">
              {apps.map(app => (
                <div key={app.name} className="border-t py-2">
                  <p className="mb-1 font-medium wrap-anywhere">{app.name}</p>
                  <p>Containers ({app.containers}) · {formatBinaryBytes(app.writable_bytes)}</p>
                  {!writableOnly && <p>Volumes ({app.volumes}) · {formatBinaryBytes(app.volume_bytes)}</p>}
                  {app.unknown_sizes > 0 && <p className="text-muted-foreground">{app.unknown_sizes} sizes unknown</p>}
                </div>
              ))}
            </div>
          </details>
        </>
      )}
    </Card>
  );
}
