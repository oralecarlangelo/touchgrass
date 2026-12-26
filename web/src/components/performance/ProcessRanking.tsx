import { useCallback, useEffect, useState } from 'react';

import { Button } from '@/components/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { fetchResourceProcesses, type ResourceSample } from '@/lib/api.ts';
import { bytes, cpu, writes } from '@/lib/diagnostics.ts';
import { usePanelRead } from '@/lib/use-panel-read.ts';

const metrics = [['cpu', 'Host CPU', cpu], ['rss', 'RSS', bytes], ['write_bps', 'Writes', writes]] as const;

export default function ProcessRanking({ target, onUnauthorized }: { target: ResourceSample; onUnauthorized: () => void }) {
  const { id, generation } = target;
  const [attempt, setAttempt] = useState(0);
  const [cooling, setCooling] = useState(false);
  const [order, setOrder] = useState<typeof metrics[number][0]>('cpu');
  const read = useCallback((signal: AbortSignal) => fetchResourceProcesses(id, generation, signal), [id, generation]);
  const { data, loading, error } = usePanelRead(generation, attempt > 0 ? read : null, attempt, onUnauthorized);
  useEffect(() => {
    if (!attempt) return;
    const timer = window.setTimeout(() => setCooling(false), 5000);
    return () => window.clearTimeout(timer);
  }, [attempt]);
  const sample = () => {
    setCooling(true);
    setAttempt((n) => n + 1);
  };
  const rows = [...(data?.processes ?? [])].sort((a, b) => (b[order] ?? -1) - (a[order] ?? -1));
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="font-medium">Processes</h3>
        <Button size="sm" variant="outline" disabled={loading || cooling} onClick={sample}>
          {loading ? 'Sampling…' : data ? 'Refresh processes' : 'Sample processes'}
        </Button>
      </div>
      {error && <p role="alert" className="text-destructive">{error}</p>}
      {!error && data && (
        <>
          {data.truncated && <p role="status">Partial coverage. The process scan reached its limit.</p>}
          {rows.length ? <Table>
            <TableHeader><TableRow>
              <TableHead>Process</TableHead><TableHead>PID</TableHead>
              {metrics.map(([key, label]) => <TableHead key={key} className="text-right" aria-sort={order === key ? 'descending' : 'none'}>
                <button onClick={() => setOrder(key)}>{label}{order === key && ' ↓'}</button>
              </TableHead>)}
            </TableRow></TableHeader>
            <TableBody>{rows.map((row) => (
              <TableRow key={row.pid}>
                <TableCell>{row.name}</TableCell><TableCell>{row.pid}</TableCell>
                {metrics.map(([key, , format]) => <TableCell key={key} className="text-right font-mono">{format(row[key])}</TableCell>)}
              </TableRow>
            ))}</TableBody>
          </Table> : <p>No readable processes remain.</p>}
        </>
      )}
      <p className="text-muted-foreground text-xs">
        One-second snapshot. Refresh after five seconds. Missing counters appear as dashes. RSS includes shared memory.
      </p>
    </div>
  );
}
