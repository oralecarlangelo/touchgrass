import type { SystemSnapshot } from '@/lib/api.ts';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';

export default function ClusterFleet({ cluster, unavailable }: {
  cluster: SystemSnapshot['cluster'];
  unavailable: boolean;
}) {
  if (!cluster) return null;
  if (cluster.paused && !unavailable) {
    return <Card><CardHeader><CardTitle>Kubernetes · {cluster.cluster}</CardTitle>
      <CardDescription>{cluster.namespace} · Observer paused by operator. No current replica data.</CardDescription>
    </CardHeader></Card>;
  }
  const stale = unavailable || cluster.stale;
  return (
    <Card>
      <CardHeader>
        <CardTitle>Kubernetes · {cluster.cluster || 'Waiting for a report'}</CardTitle>
        <CardDescription>
          {cluster.namespace && <span>{cluster.namespace} · </span>}
          {stale ? 'Report unavailable or stale. Refresh the observer.' : (
            <time dateTime={cluster.at}>Reported {new Date(cluster.at).toLocaleString()}</time>
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">
        {!stale && !cluster.deployments.length && <p>No deployments in this namespace.</p>}
        {!stale && cluster.deployments.map((d) => (
          <section className="rounded-lg border p-4" key={d.uid}>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 className="font-semibold">{d.name}</h2>
              <Badge variant={d.ready < d.desired ? 'destructive' : 'outline'}>{d.ready} ready / {d.desired} desired</Badge>
            </div>
            <p className="mt-2 text-sm text-muted-foreground">
              {d.current} current · {d.updated} updated · {d.available} available
            </p>
            {d.scaling ? (
              <p className="mt-2 text-sm">
                Autoscaler {d.scaling.minimum}–{d.scaling.maximum} pods · Recommended {d.scaling.recommended ?? '—'}
                {d.scaling.target != null && <> · CPU {d.scaling.cpu == null ? 'pending' : d.scaling.cpu + '%'} of request / {d.scaling.target}% target</>}
                {d.scaling.limited && ' · Scaling limited'}
              </p>
            ) : <p className="mt-2 text-sm">No horizontal autoscaler</p>}
            {d.pods && (
              <details className="mt-3 rounded-md border p-3 text-sm">
                <summary className="cursor-pointer font-medium">Pods ({d.pods.length}) · readiness, restarts and logs</summary>
                {d.pods.map(pod => (
                  <div key={pod.uid} className="mt-3 border-t pt-3">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="break-all font-mono">{pod.name}</span>
                      <Badge variant={pod.ready && pod.phase === 'Running' ? 'outline' : 'destructive'}>
                        {pod.phase} · {pod.ready ? 'ready' : 'not ready'}
                      </Badge>
                    </div>
                    {pod.containers.map(c => (
                      <div key={c.name} className="mt-2">
                        {c.name} · {c.ready ? 'ready' : 'not ready'} · Restarts {c.restarts}
                        <div className="text-muted-foreground text-xs">
                          {c.log_status === 'sampled' ? 'Log events · latest approved categories only' : 'Log events · ' + (c.log_status ?? 'disabled')}
                          {c.log_status === 'sampled' && !c.events?.length && ' · No matches in sample'}
                        </div>
                        {c.events?.map((event, i) => (
                          <p key={i} className="font-mono text-xs"><time dateTime={event.at}>{new Date(event.at).toLocaleString()}</time> · {event.event}</p>
                        ))}
                      </div>
                    ))}
                  </div>
                ))}
              </details>
            )}
          </section>
        ))}
      </CardContent>
    </Card>
  );
}
