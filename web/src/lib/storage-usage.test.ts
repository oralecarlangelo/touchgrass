import { describe, expect, it } from 'vitest';

import type { StorageUsage } from './api';
import { snapshotHeartbeat } from './heartbeat';
import { storageUsageDetail } from './storage-usage';

const observedAt = '2026-11-29T00:00:00Z';

function usage(overrides: Partial<StorageUsage['freshness']>, missing?: StorageUsage['missing']): StorageUsage {
  return {
    sampled_at: observedAt,
    image_layers_bytes: 1,
    entries: [],
    freshness: { observed_at: observedAt, complete: true, stale: false, ...overrides },
    missing,
  } as StorageUsage;
}

describe('storageUsageDetail', () => {
  it('says nothing when every part was measured', () => {
    expect(storageUsageDetail(usage({}, []))).toBeUndefined();
    expect(storageUsageDetail(usage({}))).toBeUndefined();
  });

  it('names parts that could not be measured because the server was busy', () => {
    const detail = storageUsageDetail(usage({ complete: false, last_error_category: 'timeout' }, ['containers', 'build_cache']));
    expect(detail).toContain('Some sizes could not be measured this time: containers, build cache.');
    expect(detail).toContain('The server was too busy to finish in time.');
  });

  it('explains a timeout with nothing collected in plain words', () => {
    const value = usage({ observed_at: null, complete: false, stale: true, last_error_category: 'timeout' });
    expect(storageUsageDetail(value)).toBe('Docker took too long to report disk usage. This usually happens when the server is very busy. It will try again in a few minutes.');
    expect(snapshotHeartbeat(value.freshness)).toBe('unavailable');
  });

  it('keeps the existing wording for other failures', () => {
    expect(storageUsageDetail(usage({ observed_at: null, stale: true, last_error_category: 'collection_failed' })))
      .toBe('Docker accounting failed. Check daemon access and verify that Docker can report disk usage.');
    expect(storageUsageDetail(usage({ observed_at: null, stale: true, last_error_category: 'not_collected' })))
      .toBe('Waiting for the first disk accounting sample.');
  });
});
