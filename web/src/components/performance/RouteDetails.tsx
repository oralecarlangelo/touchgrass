import { useCallback } from 'react';

import { fetchPerformanceRoutes, type PerformanceFilters, type PerformanceRouteRow } from '@/lib/api.ts';
import { formatBytes } from '@/lib/format.ts';
import { formatPercentile } from '@/lib/performance.ts';
import { usePanelRead } from '@/lib/use-panel-read.ts';
import { PanelError } from './PerformancePanel.tsx';

type Snapshot = PerformanceRouteRow['previous'];

interface Fact {
  label: string;
  value: (row: Snapshot) => string;
}

const slowCount: Fact = {
  label: 'Over 5 s',
  value: (row) => `${row.over_5s_count.toLocaleString()} of ${row.request_count.toLocaleString()}`,
};

const browserFacts: Fact[] = [
  { label: 'Average load', value: (row) => formatPercentile(row.average_ms) },
  slowCount,
];

const httpFacts: Fact[] = [
  { label: 'Average response', value: (row) => formatPercentile(row.average_ms) },
  { label: 'Server time', value: (row) => formatPercentile(row.average_upstream_ms) },
  { label: 'First byte', value: (row) => formatPercentile(row.average_header_ms) },
  { label: 'Average size', value: (row) => formatBytes(Math.round(row.average_response_bytes)) },
  slowCount,
];

// "none", "multiple" and "other" are stored in place of an unusable name.
const placeholders: Record<'http' | 'browser', Record<string, string>> = {
  http: { none: 'Proxy only', multiple: 'Several servers', other: 'Unrecognized name' },
  browser: { none: 'Not recorded', multiple: 'Several requests', other: 'Unrecognized name' },
};

export default function RouteDetails({ route, browser, filters, onUnauthorized }: {
  route: PerformanceRouteRow;
  browser: boolean;
  filters: PerformanceFilters;
  onUnauthorized: () => void;
}) {
  const { method, route_family: routeFamily } = route;
  const read = useCallback((signal: AbortSignal) => fetchPerformanceRoutes({
    ...filters,
    ...(browser ? { browserKind: method as PerformanceFilters['browserKind'] } : { method }),
    routeFamily,
    groupBy: 'upstream',
    sort: 'request_count',
    limit: 100,
  }, signal), [browser, filters, method, routeFamily]);
  const upstreams = usePanelRead(`${method}:${routeFamily}`, read, 0, onUnauthorized);
  const names = placeholders[browser ? 'browser' : 'http'];
  const title = browser ? 'Waited on' : 'Served by';

  return (
    <div className="space-y-4 py-2">
      <dl className="grid grid-cols-2 gap-x-4 gap-y-3 sm:grid-cols-3 lg:grid-cols-5">
        {(browser ? browserFacts : httpFacts).map(({ label, value }) => (
          <div key={label}>
            <dt className="text-muted-foreground text-xs">{label}</dt>
            <dd className="text-sm font-semibold tabular-nums">{value(route)}</dd>
            <dd className="text-muted-foreground text-xs tabular-nums">
              {route.previous.request_count ? `Previous ${value(route.previous)}` : 'No prior sample'}
            </dd>
          </div>
        ))}
      </dl>
      {!browser && (
        <p className="text-muted-foreground text-xs">
          Server time is the average until the app finished answering; first byte is when it started. Both skip
          requests the proxy answered itself. An average response well above server time usually points to the
          connection, not the app.
        </p>
      )}
      <PanelError name={title.toLowerCase()} error={upstreams.error} retry={upstreams.retry} />
      {upstreams.loading && upstreams.data === null && <p role="status" className="text-sm">Loading breakdown…</p>}
      {upstreams.data !== null && upstreams.data.length > 0 && (
        <section aria-label={title}>
          <h4 className="text-muted-foreground text-xs">{title}</h4>
          <ul className="divide-y">
            {upstreams.data.map((row) => (
              <li key={row.upstream} className="flex flex-wrap justify-between gap-x-4 py-2 text-xs">
                <span className="font-medium break-all">{names[row.upstream ?? 'none'] ?? row.upstream}</span>
                <span className="text-muted-foreground tabular-nums">
                  {[
                    `${row.request_count.toLocaleString()} ${browser ? 'loads' : 'requests'}`,
                    `average ${formatPercentile(row.average_ms)}`,
                    `p95 ${formatPercentile(row.p95_ms, row.p95_above_5s)}`,
                    `${row.over_5s_count.toLocaleString()} over 5 s`,
                  ].join(' · ')}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}
