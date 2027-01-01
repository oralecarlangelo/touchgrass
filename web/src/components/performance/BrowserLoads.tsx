import { useCallback, useState } from 'react';

import { Button } from '@/components/ui/button';
import { fetchPerformanceRoutes, type PerformanceFilters } from '@/lib/api.ts';
import { usePanelRead } from '@/lib/use-panel-read.ts';
import { DetailsPanel, PanelError } from './PerformancePanel.tsx';
import RouteTable from './RouteTable.tsx';

const kinds = { PAGE: 'First load', NAV: 'Navigation', LOAD: 'In-page loads' };

export default function BrowserLoads({ filters, scope, enabled, refresh, onUnauthorized }: {
  filters: PerformanceFilters;
  scope: string;
  enabled: boolean;
  refresh: number;
  onUnauthorized: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [kind, setKind] = useState<keyof typeof kinds>('PAGE');
  const read = useCallback((signal: AbortSignal) =>
    fetchPerformanceRoutes({ ...filters, browserKind: kind, limit: 100 }, signal), [filters, kind]);
  const panel = usePanelRead(scope + ':' + kind, enabled && open ? read : null, refresh, onUnauthorized);
  return (
    <DetailsPanel title="Page loads" description="Compare screens and in-page loading times" onChange={setOpen}>
      <div role="group" aria-label="Loading stage" className="flex flex-wrap gap-2">
        {(Object.keys(kinds) as (keyof typeof kinds)[]).map(key => (
          <Button key={key} aria-pressed={key === kind} variant={key === kind ? 'default' : 'outline'}
            onClick={() => setKind(key)}>{kinds[key]}</Button>
        ))}
      </div>
      <PanelError name="page loads" error={panel.error} retry={panel.retry} />
      {panel.loading && <p role="status">Loading browser samples…</p>}
      {panel.data !== null && (
        <RouteTable browser routes={panel.data} filters={filters} onUnauthorized={onUnauthorized} />
      )}
    </DetailsPanel>
  );
}
