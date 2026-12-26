import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Card, CardHeader, CardContent, CardTitle, CardDescription } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { fetchDiagnostics } from '@/lib/api.ts';
import { bytes, cpu, growth, stale, writes } from '@/lib/diagnostics.ts';
import { formatTime } from '@/lib/format.ts';
import { usePanelRead } from '@/lib/use-panel-read.ts';
import ErrorState from '../ErrorState.tsx';

const metrics = [
  ['cpu', 'Host CPU', cpu], ['anon', 'Anonymous memory', bytes], ['anon_growth', '30m growth', growth],
  ['write_bps', 'Writes', writes],
] as const;

export default function FleetDiagnostics({ onUnauthorized }: { onUnauthorized: () => void }) {
  const { data, retry, error, loading } = usePanelRead('diagnostics', fetchDiagnostics, 0, onUnauthorized);
  const [sort, setSort] = useState<typeof metrics[number][0]>('cpu');
  if (error) return <ErrorState title="Diagnostics unavailable" message={error} onRetry={retry} />;
  if (!data) return <Skeleton className="h-64" aria-label="Reading resource samples" />;
  return (
    <div className="space-y-4 text-sm">
      <div className="flex items-center justify-between gap-2">
        <p className="text-muted-foreground">
          {!data.enabled ? 'Resource sampling is disabled on this host.'
            : !data.samples?.length ? 'No samples yet. Check cgroup v2 coverage and sampling permissions.'
              : 'Open a target for trends, processes and CPU flame graphs. Growth tracks anonymous memory over 30 minutes. A dash means unavailable.'}
        </p>
        <Button size="sm" variant="outline" disabled={loading} onClick={retry}>Refresh</Button>
      </div>
      {[true, false].map((host) => {
        const rows = (data.samples ?? []).filter((s) => s.id.startsWith('host:') === host)
          .sort((a, b) => (b[sort] ?? -Infinity) - (a[sort] ?? -Infinity));
        if (!rows.length) return null;
        return (
          <Card key={String(host)}>
            <CardHeader>
              <CardTitle>{host ? 'Host daemons' : 'Containers'}</CardTitle>
              <CardDescription>
                {host ? 'These costs are separate from container usage.' : 'Only targets with samples appear here.'}
              </CardDescription>
            </CardHeader>
            <CardContent>
              <Table>
                <TableHeader><TableRow>
                  <TableHead>Target</TableHead>
                  {metrics.map(([key, label]) => (
                    <TableHead key={key} className="text-right" aria-sort={key === sort ? 'descending' : 'none'}>
                      <button className="hover:underline" onClick={() => setSort(key)}>
                        {label}{sort === key && <span aria-hidden> ↓</span>}
                      </button>
                    </TableHead>
                  ))}
                  <TableHead>Sampled</TableHead>
                </TableRow></TableHeader>
                <TableBody>{rows.map((row) => (
                  <TableRow key={row.id}>
                    <TableCell><a className="font-medium underline underline-offset-4"
                      href={`#/fleet?diagnostics=${encodeURIComponent(row.id)}`}>{row.name || row.id.slice(0, 16)}</a></TableCell>
                    {metrics.map(([key, , format]) => (
                      <TableCell key={key} className="text-right font-mono tabular-nums">{format(row[key])}</TableCell>
                    ))}
                    <TableCell className="text-muted-foreground text-xs">
                      <time dateTime={row.at}>{formatTime(row.at)}</time>{stale(row.at) && ' · Stale'}
                    </TableCell>
                  </TableRow>
                ))}</TableBody>
              </Table>
            </CardContent>
          </Card>
        );
      })}
    </div>
  );
}
