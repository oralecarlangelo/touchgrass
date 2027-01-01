import { Fragment, useState } from 'react';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { ChevronRight, Route } from 'lucide-react';

import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import type { PerformanceFilters, PerformanceRouteRow } from '@/lib/api.ts';
import { formatPercentile } from '@/lib/performance.ts';
import RouteDetails from './RouteDetails.tsx';

type Snapshot = PerformanceRouteRow['previous'];
const metrics = {
  time: {
    label: 'Total time', color: 'bg-sky-500',
    value: (row: Snapshot) => row.average_ms * row.request_count,
    format: (row: Snapshot) => {
      const ms = row.average_ms * row.request_count;

      return ms >= 60000 ? (ms / 60000).toFixed(1) + ' min' : formatPercentile(ms);
    },
    hint: 'Average response time × requests. Busy routes can add up even when individual calls are fast.',
  },
  tail: {
    label: 'P95 latency', color: 'bg-amber-500',
    // Past the last timing bucket p95_ms stays at 5,000, so rank it just above.
    value: (row: Snapshot) => row.p95_ms + (row.p95_above_5s ? 1 : 0),
    format: (row: Snapshot) => formatPercentile(row.p95_ms, row.p95_above_5s),
    hint: 'Approximate 95th percentile. Check the median to see whether delays affect most requests or just the slowest.',
  },
  errors: {
    label: 'Server errors', color: 'bg-rose-500',
    value: (row: Snapshot) => row.error_count,
    format: (row: Snapshot) => row.error_count.toLocaleString(),
    hint: 'HTTP 5xx responses. Compare the error rate with volume before investigating failures.',
  },
};

function p95Change(route: PerformanceRouteRow): string {
  if (route.previous.p95_ms <= 0) {
    return 'new';
  }

  // No percentage exists once a side is past the last timing bucket.
  if (route.p95_above_5s) {
    return route.previous.p95_above_5s ? 'still > 5 s' : 'now > 5 s';
  }

  if (route.previous.p95_above_5s) {
    return 'was > 5 s';
  }

  const change = ((route.p95_ms - route.previous.p95_ms) / route.previous.p95_ms) * 100;

  return `${change >= 0 ? '+' : ''}${change.toFixed(0)}%`;
}

export default function RouteTable({ routes, browser = false, filters, onUnauthorized }: {
  routes: PerformanceRouteRow[];
  browser?: boolean;
  filters: PerformanceFilters;
  onUnauthorized: () => void;
}) {
  const [openRow, setOpenRow] = useState<string | null>(null);
  const [sort, setSort] = useState<keyof typeof metrics>('time');
  const [search, setSearch] = useState('');
  const term = search.toLowerCase().trim().replace(/[_ ]+/g, '_');
  const metric = metrics[sort];
  const ranked = routes.filter(row => row.route_family.includes(term) || row.method.toLowerCase().includes(term)).sort((a, b) => metric.value(b) - metric.value(a) || b.request_count - a.request_count);
  const leaders = ranked.filter(row => metric.value(row) > 0).slice(0, 6);
  const max = Math.max(1, ...leaders.flatMap(row => [metric.value(row), metric.value(row.previous)]));
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Route className="h-4 w-4" aria-hidden />
          Where to investigate
        </CardTitle>
        <CardDescription>{browser ? 'PAGE = first load · NAV = navigation · LOAD = later loading activity. Estimates from visible browser sessions.' : 'HTTP response times by route group. Browser rendering is excluded.'}</CardDescription>
      </CardHeader>
      <CardContent>
        {routes.length === 0 ? (
          <p className="text-muted-foreground rounded-md border border-dashed p-6 text-center text-sm">
            {browser ? 'No browser samples in this range. Check the browser reporter and collector.' : 'No HTTP samples in this range. Check the Nginx collector and selected service before widening the range.'}
          </p>
        ) : (
          <div className="space-y-4">
            <div role="group" aria-label="Rank routes by" className="flex flex-wrap gap-1.5">
              {(Object.keys(metrics) as (keyof typeof metrics)[]).filter(key => !browser || key !== 'errors').map(key => (
                <Button key={key} size="sm" variant={sort === key ? 'default' : 'outline'}
                  aria-pressed={sort === key} onClick={() => setSort(key)}>{metrics[key].label}</Button>
              ))}
            </div>
            <Input type="search" aria-label="Filter route groups" placeholder="Filter by section or method" value={search}
              onChange={event => setSearch(event.target.value)} className="max-w-sm" />
            <p className="text-muted-foreground text-sm">{browser ? sort === 'time' ? 'Cumulative load time. Start with the screens where delays add up most.' : 'Approximate time by which 95% of observed loads settled.' : metric.hint}</p>
            {routes.length >= 100 && <p className="text-sm">Showing the 100 highest P95 groups. Narrow the service or time range for more detail.</p>}
            {routes.some(row => row.route_family === 'other') && (
              <p className="text-muted-foreground text-xs">Other combines unmapped requests. Review the route map before attributing these to a screen.</p>
            )}
            {ranked.length === 0 ? <p role="status">No matching groups.</p> : leaders.length === 0 ? <p role="status">{sort === 'errors' ? 'No server errors recorded in these groups.' : 'No measurable latency in these groups.'}</p> : (
              <figure aria-label={metric.label + ' by route'} className="space-y-3">
                <figcaption className="text-muted-foreground flex flex-wrap items-center gap-3 text-xs">
                  <span><span className={'mr-1 inline-block size-2 rounded-sm ' + metric.color} />Selected window</span>
                  <span><span className="bg-foreground mr-1 inline-block h-3 w-0.5 align-middle" />Previous window</span>
                </figcaption>
                {leaders.map(row => (
                  <div key={row.method + row.route_family} className="grid items-center gap-x-4 gap-y-1 sm:grid-cols-[minmax(10rem,1fr)_2fr_9rem]">
                    <div className="text-sm font-medium break-words">
                      <span className="text-muted-foreground mr-1 font-mono text-xs">{row.method}</span>
                      <span className="capitalize">{row.route_family.replace(/_/g, ' ')}</span>
                      <div className="text-muted-foreground text-xs font-normal">{row.request_count.toLocaleString()} {browser ? 'loads' : row.request_count === 1 ? 'request' : 'requests'}{row.request_count < 20 && ' · Small sample'}</div>
                    </div>
                    <div aria-hidden className="bg-muted relative h-3 rounded-sm">
                      <div className={'h-full rounded-sm ' + metric.color} style={{ width: metric.value(row) / max * 100 + '%' }} />
                      {row.previous.request_count > 0 && <span className="bg-foreground absolute -top-1 h-5 w-0.5 -translate-x-1/2" style={{ left: metric.value(row.previous) / max * 100 + '%' }} />}
                    </div>
                    <div className="text-sm font-semibold tabular-nums sm:text-right">
                      {metric.format(row)}
                      <span className="text-muted-foreground ml-2 text-xs font-normal sm:ml-0 sm:block">
                        {row.previous.request_count ? 'Previous ' + metric.format(row.previous) : 'No prior sample'}
                      </span>
                    </div>
                  </div>
                ))}
              </figure>
            )}
            <p className="text-muted-foreground text-xs">Percentiles are rounded up to the next timing step: 10, 25, 50, 100, 250 or 500 ms, then 1, 2.5 or 5 s. A p95 of 500 ms means 95% took 500 ms or less, and anything slower than the last step shows as &gt; 5 s. Fewer than 20 samples can make P95 unstable.</p>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Route</TableHead>
                  <TableHead className="text-right">{browser ? 'Loads' : 'Requests'}</TableHead>
                  <TableHead className="text-right">p50</TableHead>
                  <TableHead className="text-right">p95</TableHead>
                  <TableHead className="text-right">p99</TableHead>
                  {!browser && <TableHead className="text-right">5xx</TableHead>}
                  <TableHead className="text-right">p95 change</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {ranked.map((route) => {
                  const key = `${route.method}:${route.route_family}`;
                  const open = openRow === key;

                  return (
                    <Fragment key={key}>
                      <TableRow>
                        <TableCell>
                          <Button variant="ghost" size="sm" className="-ml-2" aria-expanded={open}
                            aria-label={`Details for ${route.method} ${route.route_family}`}
                            onClick={() => setOpenRow(open ? null : key)}>
                            <ChevronRight className={open ? 'rotate-90' : ''} aria-hidden />
                            <Badge variant="outline">{route.method}</Badge>
                            <code className="text-xs">{route.route_family}</code>
                          </Button>
                        </TableCell>
                        <TableCell className="text-right font-mono text-xs">
                          {route.request_count.toLocaleString()}
                        </TableCell>
                        <TableCell className="text-right font-mono text-xs">
                          {formatPercentile(route.p50_ms, route.p50_above_5s)}
                        </TableCell>
                        <TableCell className="text-right font-mono text-xs">
                          {formatPercentile(route.p95_ms, route.p95_above_5s)}
                        </TableCell>
                        <TableCell className="text-right font-mono text-xs">
                          {formatPercentile(route.p99_ms, route.p99_above_5s)}
                        </TableCell>
                        {!browser && <TableCell className="text-right font-mono text-xs">
                          {route.error_count.toLocaleString()} · {route.error_rate.toFixed(2)}%
                        </TableCell>}
                        <TableCell className="text-right">
                          <Badge variant={route.previous.p95_ms > 0 && metrics.tail.value(route) > metrics.tail.value(route.previous) ? 'destructive' : 'secondary'}>
                            {p95Change(route)}
                          </Badge>
                        </TableCell>
                      </TableRow>
                      {open && (
                        <TableRow>
                          <TableCell colSpan={browser ? 6 : 7} className="whitespace-normal">
                            {/* Stays in view while the wider table scrolls sideways on a phone. */}
                            <div className="sticky left-2 max-w-[calc(100vw-8rem)]">
                              <RouteDetails route={route} browser={browser} filters={filters} onUnauthorized={onUnauthorized} />
                            </div>
                          </TableCell>
                        </TableRow>
                      )}
                    </Fragment>
                  );
                })}
              </TableBody>
            </Table>
          </div>
        )}
      </CardContent>
    </Card>
  );
}
