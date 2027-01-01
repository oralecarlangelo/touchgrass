import { useEffect, useState } from 'react';

import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import type { HostCheck } from '@/lib/api.ts';
import { formatTime } from '@/lib/format.ts';

const labels = {
  ok: 'No issues reported',
  review: 'Needs review',
  error: 'Check failed',
  unavailable: 'Unavailable',
  stale: 'Stale',
};

export default function HostCheckPanel({ check, failed }: { check: HostCheck; failed: boolean }) {
  const expires = Date.parse(check.checked_at ?? '') + 35 * 60_000;
  const [expired, setExpired] = useState(() => Date.now() >= expires);
  useEffect(() => {
    if (!Number.isFinite(expires) || expired) return;
    const timer = window.setTimeout(() => setExpired(true), Math.max(0, expires - Date.now()));
    return () => window.clearTimeout(timer);
  }, [expires, expired]);

  const state = failed ? 'unavailable' : expired ? 'stale' : check.state;
  const current = state === 'ok' || state === 'review';
  const counts = Object.entries(check.counts ?? {});
  return (
    <Alert variant={current ? 'default' : 'destructive'}>
      <AlertTitle className="flex flex-wrap items-center gap-2">
        {check.label ?? 'Host check'}
        <Badge variant={state === 'ok' ? 'secondary' : 'destructive'}>{labels[state]}</Badge>
      </AlertTitle>
      <AlertDescription>
        {check.checked_at && <p>Checked {formatTime(check.checked_at)}</p>}
        {current && counts.length > 0 && (
          <>
            <dl className="flex flex-wrap gap-x-6 gap-y-2 py-1">
              {counts.map(([name, count]) => (
                <div className="flex gap-2" key={name}>
                  <dt className="break-all first-letter:uppercase">{name.replace(/_/g, ' ')}</dt>
                  <dd className="font-semibold tabular-nums">{count}</dd>
                </div>
              ))}
            </dl>
            <p>Counts may overlap. One item can appear in several categories.</p>
          </>
        )}
        {!current && <p>Current counts are unknown. Refresh or check the reporting service.</p>}
      </AlertDescription>
    </Alert>
  );
}
