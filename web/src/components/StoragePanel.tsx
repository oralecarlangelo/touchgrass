import { useEffect, useState } from 'react';
import { ChevronDown, CircleCheck, CircleHelp, Clock3, HardDrive, Layers, RefreshCw, TriangleAlert } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import ApplicationUsage from './storage/ApplicationUsage';
import BackupUsage from './storage/BackupUsage';
import CacheUsage from './storage/CacheUsage';
import CapacityOverview from './storage/CapacityOverview';
import { fetchStorageUsage, fetchSystem, isUnauthorized, type StorageAdmission, type StorageUsage, type SystemSnapshot } from '@/lib/api';
import { formatBinaryBytes, formatTime, timeAgo } from '@/lib/format';
import { snapshotHeartbeat } from '@/lib/heartbeat.ts';
import { storageUsageDetail } from '@/lib/storage-usage.ts';
import HeartbeatStatus from './HeartbeatStatus.tsx';

export default function StoragePanel({ revision, onUnauthorized }: { revision: number; onUnauthorized: () => void }) {
  const [usage, setUsage] = useState<StorageUsage | null>(null);
  const [host, setHost] = useState<SystemSnapshot | null>(null);
  const [usageError, setUsageError] = useState('');
  const [hostError, setHostError] = useState('');
  const [usageLoading, setUsageLoading] = useState(true);
  const [hostLoading, setHostLoading] = useState(true);
  const [refreshAttempt, setRefreshAttempt] = useState(0);
  const showDocker = !host?.docker_polling_disabled;
  useEffect(() => {
    const controller = new AbortController();
    setUsageLoading(true);
    void fetchStorageUsage(controller.signal).then((next) => {
      if (!controller.signal.aborted) { setUsage(next); setUsageError(''); }
    }).catch((error: unknown) => {
      if (controller.signal.aborted) return;
      if (isUnauthorized(error)) { onUnauthorized(); return; }
      setUsageError('Storage report unavailable.');
    }).finally(() => { if (!controller.signal.aborted) setUsageLoading(false); });
    return () => controller.abort();
  }, [onUnauthorized, refreshAttempt, revision]);
  useEffect(() => {
    const controller = new AbortController();
    setHostLoading(true);
    void fetchSystem(controller.signal).then((next) => {
      if (!controller.signal.aborted) { setHost(next); setHostError(''); }
    }).catch((error: unknown) => {
      if (controller.signal.aborted) return;
      if (isUnauthorized(error)) { onUnauthorized(); return; }
      setHostError('Host capacity unavailable.');
    }).finally(() => { if (!controller.signal.aborted) setHostLoading(false); });
    return () => controller.abort();
  }, [onUnauthorized, refreshAttempt, revision]);
  const loading = usageLoading || hostLoading;
  const pending = !usage && usageLoading;
  const observedAt = usage?.freshness.observed_at;
  const fresh = observedAt && !usageError && !usage?.freshness.stale;
  const current = fresh && usage?.freshness.complete && !usage.missing?.length;
  const volumesMissing = !!fresh && usage?.missing?.length === 1 && usage.missing[0] === 'volumes';
  const measuringVolumes = volumesMissing && !usage?.freshness.last_error_category;
  const apps = current || (volumesMissing && usage?.applications?.length) ? usage?.applications : undefined;
  const capacity = usage?.capacity;
  const stale = !!usageError || !capacity?.sampled_at || capacity.stale || capacity.status === 'unknown';
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <h1 className="mr-auto flex items-center gap-2 text-xl font-semibold tracking-tight">
          <HardDrive className="size-5" aria-hidden />Storage management
        </h1>
        {usage?.admission && <Admission data={usage.admission} unavailable={stale} capacity={capacity} />}
        <Button variant="outline" size="sm" disabled={loading} onClick={() => setRefreshAttempt(attempt => attempt + 1)}>
          <RefreshCw className={loading ? 'motion-safe:animate-spin' : ''} aria-hidden />Refresh usage
        </Button>
      </div>
      {hostError && <p role="alert" className="text-destructive text-sm">{hostError}{host && !usage?.capacity ? ' Showing last known host capacity.' : ''}</p>}
      {usageError && <p role="alert" className="text-destructive text-sm">{usageError}{usage ? ' Showing last known figures.' : ''}</p>}
      <CapacityOverview data={usage?.capacity} host={host} pending={loading} refreshFailed={usage?.capacity ? !!usageError : !!hostError} />
      {!showDocker && <p className="text-sm text-muted-foreground">Docker accounting and image management are off.</p>}
      {showDocker && usage && !current && (
        <HeartbeatStatus
          label="Docker accounting"
          state={measuringVolumes ? 'waiting' : usageError && observedAt ? 'stale' : snapshotHeartbeat(usage.freshness)}
          observedAt={observedAt}
          detail={measuringVolumes ? 'Measuring volumes…' : storageUsageDetail(usage)}
          action={usage.freshness.last_error_category === 'collection_failed'
            ? <a href="#/fleet" className="inline-block underline underline-offset-4">Open Fleet</a> : null}
        />
      )}
      <div className={showDocker ? 'grid min-w-0 gap-4 md:grid-cols-2 xl:grid-cols-3' : ''}>
        {showDocker && <ApplicationUsage apps={apps} writableOnly={volumesMissing} pending={pending} />}
        {showDocker && <CacheUsage data={current || volumesMissing ? usage?.cleanup : null} pending={pending} />}
        <BackupUsage data={usage?.backups} pending={pending} />
      </div>
      {showDocker && usage && observedAt && <DockerInventory usage={usage} sampledAt={observedAt} />}
    </>
  );
}

function Admission({ data, unavailable, capacity }: { data: StorageAdmission; unavailable: boolean; capacity: StorageUsage['capacity'] }) {
  // The disk sampler and admission heartbeat can straddle a threshold crossing.
  const diskRisk = data.status === 'ready' && capacity?.status === 'blocked';
  const warning = capacity?.status === 'warning';
  const status = unavailable ? 'unknown' : diskRisk ? 'blocked' : data.status;
  const Icon = { ready: warning ? TriangleAlert : CircleCheck, busy: Clock3, blocked: TriangleAlert, unknown: CircleHelp }[status];
  const reason = { disk: 'Disk', memory: 'Memory', cpu: 'CPU', active: 'Active run', unknown: '', '': '' }[diskRisk ? 'disk' : data.reason];
  const label = { ready: warning ? 'Deploy with caution' : 'Deploy ready', busy: 'Deploy busy', blocked: data.enforced && !diskRisk ? 'Deploy blocked' : 'Deploy risk', unknown: 'Deploy unknown' }[status];
  return (
    <Badge variant={status === 'blocked' ? 'destructive' : 'outline'} title="Touchgrass deployment checks">
      <Icon aria-hidden className={status === 'ready' ? (warning ? 'text-chart-3' : 'text-chart-2') : ''} />{label}
      {status !== 'unknown' && reason && ` · ${reason}`}
      {!data.enforced && status !== 'busy' && ' · Advisory'}
    </Badge>
  );
}

function DockerInventory({ usage, sampledAt }: { usage: StorageUsage; sampledAt: string }) {
  const [expanded, setExpanded] = useState(false);
  return (
    <details className="group min-w-0 rounded-xl border bg-card" onToggle={event => setExpanded(event.currentTarget.open)}>
      <summary className="flex cursor-pointer list-none flex-wrap items-center gap-x-3 gap-y-1 rounded-xl px-4 py-3 text-sm focus-visible:ring-2 focus-visible:ring-ring">
        <span className="flex items-center gap-2 font-medium"><Layers className="size-4 text-chart-1" aria-hidden />Docker storage ({usage.entries.length})</span>
        <span className="text-xs text-muted-foreground">Image layers · {usage.image_layers_bytes == null ? 'Unknown' : formatBinaryBytes(usage.image_layers_bytes)}</span>
        <time className="text-xs text-muted-foreground" dateTime={sampledAt} title={formatTime(sampledAt)}>{timeAgo(sampledAt)}</time>
        <ChevronDown className="ml-auto size-4 group-open:rotate-180" aria-hidden />
      </summary>
      {expanded && <div className="border-t p-4">
        <p className="mb-3 text-xs text-muted-foreground">Writable layers and volumes exclude logs, backups and bind mounts. Cache can overlap image layers. Unused volumes may still contain data.</p>
        {usage.entries.length === 0 ? <p className="text-sm">No measured objects</p> : (
          <div className="max-h-96 overflow-auto">
            <table className="w-full text-left text-sm">
              <thead className="sticky top-0 bg-card">
                <tr>{['Object', 'Project', 'Type', 'Size', 'Status'].map(field => <th scope="col" className="p-2" key={field}>{field}</th>)}</tr>
              </thead>
              <tbody>
                {usage.entries.map(entry => (
                  <tr className="border-t" key={`${entry.kind}:${entry.id}`}>
                    <td className="min-w-28 max-w-96 break-all p-2 font-mono text-xs">{entry.name}</td>
                    <td className="max-w-48 break-all p-2">{entry.project || '—'}</td>
                    <td className="p-2">{entry.kind}</td>
                    <td className="whitespace-nowrap p-2 tabular-nums">{entry.size_bytes == null ? 'Unknown' : formatBinaryBytes(entry.size_bytes)}</td>
                    <td className="p-2">{entry.status}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>}
    </details>
  );
}
