import { formatDuration } from '@/lib/format.ts';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import type { SystemSnapshot } from '@/lib/api.ts';
import { investigationHref } from '@/lib/investigation.ts';

function percent(value?: number) {
  return value == null ? '—' : value.toFixed(1) + '%';
}

function Meter({ label, value }: { label: string; value?: number }) {
  return (
    <div className="min-w-0">
      <div className="flex justify-between gap-1 text-xs">
        <span className="text-muted-foreground">{label}</span>
        <span className="tabular-nums">{percent(value)}</span>
      </div>
      <div className="mt-2 h-1.5 overflow-hidden rounded bg-muted">
        {value != null && <div className="h-full rounded bg-primary" style={{ width: value + '%' }} />}
      </div>
    </div>
  );
}

export default function MachineFleet({ machines, unavailable }: {
  machines: SystemSnapshot['machines'];
  unavailable: boolean;
}) {
  if (!machines?.length) return null;
  return (
    <Card>
      <CardHeader>
        <CardTitle>Virtual machines</CardTitle>
        <CardDescription>Service reports every 30 seconds. CPU covers all cores. Manage power in your cloud console or local operator app.</CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3 md:grid-cols-2">
        {machines.map((host) => {
          const state = unavailable ? 'unknown' : host.state;
          return (
            <section key={host.name} className="grid min-w-0 gap-3 rounded-lg border p-4">
              <div className="flex flex-wrap items-start justify-between gap-2">
                <div>
                  <h2 className="font-semibold">{host.role}</h2>
                  <p className="break-all font-mono text-xs text-muted-foreground">{host.name}</p>
                </div>
                <Badge variant={state === 'active' ? 'default' : state === 'failed' ? 'destructive' : 'outline'}>
                  Service {state}
                </Badge>
              </div>
              {!unavailable && (host.cpu_percent != null || host.memory_percent != null || host.disk_percent != null) && (
                <div className="grid grid-cols-3 gap-4">
                  <Meter label="CPU" value={host.cpu_percent} />
                  <Meter label="RAM" value={host.memory_percent} />
                  <Meter label="Disk" value={host.disk_percent} />
                </div>
              )}
              {!unavailable && host.uptime_secs != null && (
                <div className="flex flex-wrap gap-3 text-xs">
                  <span>Up {formatDuration(host.uptime_secs)}</span>
                  {host.restarts != null && <span>Auto-restarts {host.restarts}</span>}
                  {host.probe && <Badge variant={host.probe === 'failed' ? 'destructive' : 'outline'}>Probe {host.probe}</Badge>}
                </div>
              )}
              {!unavailable && host.checks?.length ? (
                <div className="divide-y rounded-md border px-3">
                  {host.checks.map(check => (
                    <div className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm" key={check.name}>
                      <span className="break-all">{check.name} · {check.kind}</span>
                      <Badge variant={check.state === 'failed' ? 'destructive' : 'outline'}>
                        {check.state !== 'ready' ? check.state : check.kind === 'systemd' ? 'active' : check.kind === 'tcp' ? 'reachable' : 'ready'}
                      </Badge>
                    </div>
                  ))}
                </div>
              ) : null}
              {host.history?.length ? (
                <details className="text-xs">
                  <summary className="cursor-pointer font-medium">Host history · {host.history.length} readings</summary>
                  <div className="mt-2 max-h-56 overflow-auto">
                    <table className="w-full text-left tabular-nums">
                      <thead><tr><th>Reported</th><th>Service</th><th>CPU</th><th>RAM</th><th>Disk</th></tr></thead>
                      <tbody>{[...host.history].reverse().map(sample => (
                        <tr key={sample.at} className="border-t">
                          <td className="py-1"><time dateTime={sample.at}>{new Date(sample.at).toLocaleString()}</time></td>
                          <td>{sample.state}</td><td>{percent(sample.cpu_percent)}</td><td>{percent(sample.memory_percent)}</td><td>{percent(sample.disk_percent)}</td>
                        </tr>
                      ))}</tbody>
                    </table>
                  </div>
                </details>
              ) : null}
              <div className="text-xs text-muted-foreground">
                {host.observed_at ? <time dateTime={host.observed_at}>Reported {new Date(host.observed_at).toLocaleString()}</time> : 'Awaiting first report'}
                {host.release && <span className="ml-2 font-mono">{host.release.slice(0, 8)}</span>}
              </div>
              <div className="flex flex-wrap gap-4 text-sm">
                {Object.entries(host.services ?? {}).map(([serviceId, name]) => (
                  <a className="underline underline-offset-4" key={serviceId} href={investigationHref('logs', {serviceId, source: 'sdk'})}>{name} logs</a>
                ))}
                {host.service_id && <a className="underline underline-offset-4" href={investigationHref('logs', {serviceId: host.service_id, source: 'sdk'})}>Service logs</a>}
                {host.console && <a className="underline underline-offset-4" href={host.console} target="_blank" rel="noreferrer">VM console ↗</a>}
              </div>
            </section>
          );
        })}
      </CardContent>
    </Card>
  );
}
