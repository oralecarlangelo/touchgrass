import type { ContainerFreshness, ServiceFreshness } from './api.ts';

export type HeartbeatState = 'waiting' | 'current' | 'degraded' | 'stale' | 'unavailable';

const collectionFailureCategories = new Set(['collection_failed', 'timeout', 'permission_denied']);

export function snapshotHeartbeat(freshness: ServiceFreshness): HeartbeatState {
  if (freshness.observed_at === null) {
    return collectionFailureCategories.has(freshness.last_error_category ?? '') ? 'unavailable' : 'waiting';
  }
  if (freshness.stale) return 'stale';
  return freshness.complete ? 'current' : 'degraded';
}

export function inventoryHeartbeat(freshness: ContainerFreshness): {
  state: HeartbeatState;
  timeLabel: string;
} {
  const timeLabel = freshness.complete ? 'Last successful sample' : 'Last attempt';
  if (freshness.last_error_category === 'docker_inventory_unavailable') return { state: 'unavailable', timeLabel };
  if (freshness.reconciled_at === null) return { state: 'waiting', timeLabel };
  if (freshness.stale) return { state: 'stale', timeLabel };
  return { state: freshness.complete ? 'current' : 'degraded', timeLabel };
}

// An incomplete fleet snapshot can still contain a fresh observation for this service.
export function serviceSnapshotStale(
  freshness: ServiceFreshness | null,
  refreshFailed: boolean,
  servicePresent: boolean,
): boolean {
  if (refreshFailed || !servicePresent) return true;
  if (freshness === null) return false;
  return freshness.expired === true || freshness.last_error_category === 'collection_failed'
    || (freshness.expired === undefined && freshness.complete && freshness.stale);
}

// Runtime metrics are collected every 30 seconds. Give delayed samples three intervals.
export function runtimeSampleStale(sampledAt: string | undefined, asOf: number): boolean {
  return sampledAt !== undefined && asOf - Date.parse(sampledAt) > 90_000;
}
