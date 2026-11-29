import type { StoragePart, StorageUsage } from './api';

const partLabels: Record<StoragePart, string> = {
  images: 'images',
  containers: 'containers',
  volumes: 'volumes',
  build_cache: 'build cache',
};

const tryAgain = 'It will try again in a few minutes.';

/** Plain-language status line for the Docker disk accounting card. */
export function storageUsageDetail(usage: StorageUsage): string | undefined {
  const { freshness } = usage;
  const category = freshness.last_error_category;
  const missing = usage.missing ?? [];
  if (freshness.observed_at === null && category === 'timeout') {
    return `Docker took too long to report disk usage. This usually happens when the server is very busy. ${tryAgain}`;
  }
  if (freshness.observed_at === null && category === 'permission_denied') {
    return `Docker did not allow us to read disk usage. Check that Touchgrass still has access to Docker. ${tryAgain}`;
  }
  if (category === 'collection_failed' && (freshness.observed_at === null || freshness.stale)) {
    return 'Docker accounting failed. Check daemon access and verify that Docker can report disk usage.';
  }
  if (freshness.stale && freshness.observed_at !== null && category === 'timeout') {
    return `Showing earlier figures. Docker took too long to report disk usage this time, which usually happens when the server is very busy. ${tryAgain}`;
  }
  if (freshness.stale && freshness.observed_at === null) return 'Waiting for the first disk accounting sample.';
  if (freshness.stale) return 'Showing the last accounting sample. Check the collector if the next sample is also late.';
  if (missing.length > 0) {
    const names = missing.map((part) => partLabels[part] ?? part).join(', ');
    const reason = category === 'timeout' ? ' The server was too busy to finish in time.'
      : category === 'permission_denied' ? ' Docker did not allow us to read them.' : '';
    return `Some sizes could not be measured this time: ${names}.${reason} Earlier figures are shown where we have them. ${tryAgain}`;
  }
  return undefined;
}
