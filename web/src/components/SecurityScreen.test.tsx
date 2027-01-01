import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import { SecurityScreenView } from './SecurityScreen.tsx';
import type { SecurityFinding, SecuritySummary } from '@/lib/api.ts';

const summary: SecuritySummary = { open: 0, critical: 0, high: 0, suppressed: 0, coverage_complete: true };
const finding: SecurityFinding = {
  id: 1, fingerprint: 'safe-fingerprint', episode: 1, container_id: 'container',
  rule_id: 'posture.docker_socket', category: 'posture', severity: 'critical', confidence: 'high',
  status: 'open', occurrence_count: 1, evidence: { docker_socket: 'true' },
  opened_at: '2026-10-29T00:00:00Z', last_seen_at: '2026-10-29T00:00:00Z',
};

describe('SecurityScreenView', () => {
  it('renders loading, error, empty, and partial coverage states', () => {
    expect(renderToStaticMarkup(<SecurityScreenView summary={null} findings={null} error={null} isAdmin={false} onRetry={() => undefined} onSelect={() => undefined} onCreatePolicy={() => undefined} />)).toContain('Loading security findings');
    expect(renderToStaticMarkup(<SecurityScreenView summary={null} findings={null} error="offline" isAdmin={false} onRetry={() => undefined} onSelect={() => undefined} onCreatePolicy={() => undefined} />)).toContain('offline');
    expect(renderToStaticMarkup(<SecurityScreenView summary={summary} findings={[]} error={null} isAdmin={false} onRetry={() => undefined} onSelect={() => undefined} onCreatePolicy={() => undefined} />)).toContain('No security findings');
    expect(renderToStaticMarkup(<SecurityScreenView summary={{ ...summary, coverage_complete: false }} findings={[finding]} error={null} isAdmin={false} onRetry={() => undefined} onSelect={() => undefined} onCreatePolicy={() => undefined} />)).toContain('Partial collector coverage');
  });

  it('keeps collector coverage visible during reads and labels recurring incidents', () => {
    const shared = {
      summary: { ...summary, coverage_complete: false },
      error: null,
      isAdmin: false,
      onRetry: () => undefined,
      onSelect: () => undefined,
      onCreatePolicy: () => undefined,
    };
    const loading = renderToStaticMarkup(<SecurityScreenView {...shared} findings={null} />);
    expect(loading).toContain('Partial collector coverage');
    expect(loading).toContain('Loading security findings');

    const collector = renderToStaticMarkup(
      <SecurityScreenView
        {...shared}
        source="collector"
        findings={[{ ...finding, container_id: 'collector:security_process', occurrence_count: 12 }]}
      />,
    );
    expect(collector).toContain('Collector incidents');
    expect(collector).toContain('Runtime process scan');
    expect(collector).toContain('12 occurrences');
  });

  it('renders a narrow-screen-safe table and admin-only policy action', () => {
    const viewer = renderToStaticMarkup(<SecurityScreenView summary={summary} findings={[finding]} error={null} isAdmin={false} onRetry={() => undefined} onSelect={() => undefined} onCreatePolicy={() => undefined} />);
    const admin = renderToStaticMarkup(<SecurityScreenView summary={summary} findings={[finding]} error={null} isAdmin onRetry={() => undefined} onSelect={() => undefined} onCreatePolicy={() => undefined} />);
    expect(viewer).toContain('overflow-x-auto');
    expect(viewer).not.toContain('New policy');
    expect(admin).toContain('New policy');
    expect(viewer).not.toContain('raw_command');
  });
});

it('keeps collector incidents out of workload totals with inactive scans', () => {
  const counts = { ...summary, high: 1, open: 1, collector_open: 1, collector_high: 1, collector_suppressed: 0, collector_critical: 0,
    collectors: [{ source: 'security_process', last_error: 'disabled', stale: false, dropped_records: 0, coverage_complete: false }] };
  const view = (source: 'collector' | 'workload') => renderToStaticMarkup(<SecurityScreenView source={source} summary={counts} findings={[]} error={null} isAdmin={false} onRetry={() => undefined} onSelect={() => undefined} onCreatePolicy={() => undefined} />);
  expect(view('workload')).toContain('Container monitoring is off');
  expect(view('workload')).not.toContain('>1</p>');
  expect(view('collector')).toContain('>1</p>');
});

it('keeps unmatched episodes and failed in-app alerts visible alongside inventory totals', () => {
  const view = (complete: boolean) => renderToStaticMarkup(<SecurityScreenView
    summary={{ ...summary, inventory_at: finding.last_seen_at, inventory_complete: complete, running_priority: 2 }}
    findings={[{ ...finding, inventory_match: 'unmatched', notification_status: 'degraded' }]}
    error={null} isAdmin={false} onRetry={() => undefined} onSelect={() => undefined} onCreatePolicy={() => undefined}
  />);
  expect(view(true)).toContain('2 active high or critical findings');
  expect(view(true)).toContain('No running match');
  expect(view(true)).toContain('In-app alert failed');
  expect(view(false)).toContain('Running matches are unknown');
  expect(view(false)).not.toContain('2 active high or critical findings');
});

it('shows only fresh aggregate counts and explains overlap', () => {
  const view = (age: number, failed = false) => renderToStaticMarkup(<SecurityScreenView
    summary={{ ...summary, host_check: { state: 'review', label: 'Queue review',
      checked_at: new Date(Date.now() - age).toISOString(), counts: { retry_limit: 3 } } }}
    summaryError={failed ? 'offline' : null}
    findings={[]} error={null} isAdmin={false} onRetry={() => undefined} onSelect={() => undefined} onCreatePolicy={() => undefined}
  />);
  expect(view(0)).toContain('Queue review');
  expect(view(0)).toContain('retry limit');
  expect(view(0)).toContain('Counts may overlap');
  expect(view(35 * 60_000)).toContain('Stale');
  expect(view(35 * 60_000)).not.toContain('retry limit');
  expect(view(0, true)).not.toContain('retry limit');
});
