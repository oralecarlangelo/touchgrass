import { useState } from 'react';
import { KeyRound, RefreshCw, Terminal } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { developerCommand, developerOverview, isUnauthorized } from '@/lib/api.ts';
import { usePanelRead } from '@/lib/use-panel-read.ts';
import { timeAgo } from '@/lib/format.ts';

const field = 'w-full rounded-md border bg-background px-3 py-2 text-sm';
const next: Record<string, string[]> = {
  requested: ['reviewed', 'rejected', 'superseded'],
  reviewed: ['applied', 'rejected', 'superseded'],
  applied: ['verified', 'rolled_back'],
  verified: ['rolled_back'],
};
const tabs = ['Grants', 'Connect MCP', 'Requests', 'History'];
const moment = (seconds: number) => new Date(seconds * 1000).toLocaleString();

export default function DeveloperAccess({
  selected,
  queue = false,
  onUnauthorized,
}: {
  selected: string;
  queue?: boolean;
  onUnauthorized: () => void;
}) {
  const { data, error, retry, loading } = usePanelRead('developer', developerOverview, 0, onUnauthorized);
  const [tab, setTab] = useState(queue ? 'Requests' : 'Grants');
  const [token, setToken] = useState('');
  const [form, setForm] = useState(false);
  const [metadata, setMetadata] = useState(false);
  const [working, setWorking] = useState(false);
  const [problem, setProblem] = useState('');
  const [done, setDone] = useState('');
  const [now, setNow] = useState(() => Date.now() / 1000);

  async function act(path: string, body: unknown, description: string) {
    if (working || !window.confirm(description)) return;
    setWorking(true);
    setProblem('');
    setDone('');
    try {
      const result = await developerCommand(path, body);
      if (result?.disabled) throw new Error('Developer access is disabled.');
      setToken(result?.Token ?? '');
      setForm(false);
      setMetadata(false);
      setDone('Saved.');
      setNow(Date.now() / 1000);
      retry();
    } catch (err) {
      if (isUnauthorized(err)) onUnauthorized();
      else setProblem(err instanceof Error ? err.message : 'Refresh and check the result.');
    } finally {
      setWorking(false);
    }
  }
  if (data?.disabled)
    return queue ? null : (
      <p className="text-sm text-muted-foreground">
        Developer access is disabled. Configure a private developer manifest to enable MCP.
      </p>
    );
  if (!data)
    return (
      <div role="status">
        {error ?? 'Loading developer access…'} {error && <Button onClick={retry}>Retry</Button>}
      </div>
    );
  const grants = data.grants.filter((g) => g.Services.includes(selected));
  const env = data.services[selected]?.Environment;
  const namesAvailable = Object.keys(data.services[selected]?.Entries ?? {}).length > 0;
  const changes = data.changes.filter((c) => queue || c.Service === selected);
  return (
    <Card className="mb-4">
      <CardContent className="space-y-4 text-sm">
        <div className="flex flex-wrap items-center gap-3">
          <KeyRound className="size-4" aria-hidden />
          <h2 className="font-semibold">{queue ? 'Environment requests' : 'Developer access'}</h2>
          <Button
            className="ml-auto"
            size="sm"
            variant="outline"
            disabled={loading}
            onClick={() => {
              setNow(Date.now() / 1000);
              retry();
            }}
          >
            <RefreshCw />
            Refresh
          </Button>
          {!queue && env && (
            <Button
              size="sm"
              onClick={() => {
                setTab('Grants');
                setForm(!form);
                setMetadata(false);
              }}
            >
              {form ? 'Cancel' : 'New grant'}
            </Button>
          )}
        </div>
        {!queue && (
          <div className="flex flex-wrap gap-1 border-b pb-3">
            {tabs.map((t) => (
              <Button
                key={t}
                size="sm"
                variant={t === tab ? 'secondary' : 'ghost'}
                aria-pressed={t === tab}
                onClick={() => {
                  setTab(t);
                  setForm(false);
                  setMetadata(false);
                }}
              >
                {t}
              </Button>
            ))}
          </div>
        )}
        {(error || problem) && (
          <p role="alert" className="text-destructive">
            {problem || error}
          </p>
        )}
        {done && <p role="status">{done}</p>}
        {form && env && (
          <form
            className="space-y-4 rounded-lg border p-4"
            onSubmit={(e) => {
              e.preventDefault();
              const f = new FormData(e.currentTarget);
              const Services = [selected, ...f.getAll('extra')];
              const Logs = f.has('logs'),
                Propose = f.has('propose');
              if (!Logs && !metadata) {
                setProblem('Select a permission.');
                return;
              }
              const rights = [Logs && 'logs', metadata && 'environment names', Propose && 'requests']
                .filter(Boolean)
                .join(', ');
              void act(
                '',
                {
                  Label: f.get('label'),
                  Subject: f.get('user'),
                  Days: Number(f.get('days')),
                  Environment: env,
                  Services,
                  Logs,
                  Metadata: metadata,
                  Propose,
                },
                'Grant ' +
                  f.get('user') +
                  ' access to ' +
                  Services.join(', ') +
                  ' in ' +
                  env +
                  ' for ' +
                  f.get('days') +
                  ' days? Rights include ' +
                  rights +
                  '.',
              );
            }}
          >
            <div className="grid gap-3 sm:grid-cols-3">
              <label>
                Purpose
                <input className={field} name="label" required maxLength={80} placeholder="Local debugging" />
              </label>
              <label>
                Touchgrass username
                <input className={field} name="user" required autoComplete="off" />
              </label>
              <label>
                Days until expiry
                <input
                  className={field}
                  type="number"
                  name="days"
                  defaultValue={7}
                  min={1}
                  max={30}
                  required
                />
              </label>
            </div>
            <fieldset>
              <legend className="font-medium">
                {env} · {selected}
              </legend>
              <div className="mt-2 flex flex-wrap gap-4">
                {Object.entries(data.services)
                  .filter(
                    ([id, m]) =>
                      id !== selected &&
                      m.Environment === env &&
                      (!metadata || Object.keys(m.Entries ?? {}).length > 0),
                  )
                  .map(([id]) => (
                    <label key={id}>
                      <input type="checkbox" name="extra" value={id} /> Also include {id}
                    </label>
                  ))}
              </div>
            </fieldset>
            <div className="flex flex-wrap gap-4">
              <label>
                <input type="checkbox" name="logs" defaultChecked /> Read sanitized logs
              </label>
              <label>
                <input
                  type="checkbox"
                  disabled={!namesAvailable}
                  checked={metadata}
                  onChange={(e) => setMetadata(e.target.checked)}
                />{' '}
                Read environment names
              </label>
              {!namesAvailable && (
                <span className="text-muted-foreground">No environment names published</span>
              )}
              {metadata && (
                <label>
                  <input type="checkbox" name="propose" /> Request changes
                </label>
              )}
            </div>
            <p className="text-muted-foreground">
              The account must already hold these permissions. No values, deployment or VM controls are
              included.
            </p>
            <Button disabled={working}>Review grant</Button>
          </form>
        )}
        {tab === 'Grants' && (
          <>
            <p className="text-muted-foreground">
              MCP clients use separate grants. SDK keys only send events.
            </p>
            {!env && <p>This service has no developer manifest.</p>}
            {!grants.length && <p>No developer grants for this service.</p>}
            {grants.map((g) => {
              const state = g.Revoked ? 'Revoked' : g.Expires <= now ? 'Expired' : 'Active';
              return (
                <div key={g.ID} className="flex flex-wrap items-center gap-3 border-t pt-3">
                  <div className="min-w-0 flex-1 space-y-1 break-words">
                    <p className="font-medium">
                      {g.Label} · {g.Subject} · {state}
                    </p>
                    <p>
                      {g.Environment} · {g.Services.join(', ')} ·{' '}
                      {[g.Logs && 'Logs', g.Metadata && 'Names', g.Propose && 'Requests']
                        .filter(Boolean)
                        .join(' / ')}
                    </p>
                    <p className="text-xs text-muted-foreground">
                      Issued by {g.Issuer} · Expires {moment(g.Expires)} · Last used{' '}
                      {g.LastUsed ? timeAgo(new Date(g.LastUsed * 1000).toISOString()) : 'never'} ·{' '}
                      {g.ID.slice(0, 8)}
                    </p>
                  </div>
                  {state === 'Active' &&
                    (['rotate', 'revoke'] as const).map((action) => (
                      <Button
                        variant="outline"
                        size="sm"
                        className="capitalize"
                        disabled={working}
                        key={action}
                        onClick={() =>
                          void act(
                            '/' + g.ID + '/' + action,
                            {},
                            action +
                              ' ' +
                              g.Label +
                              ' for ' +
                              g.Subject +
                              ' across ' +
                              g.Services.join(', ') +
                              '? The current credential will stop working immediately.',
                          )
                        }
                      >
                        {action}
                      </Button>
                    ))}
                </div>
              );
            })}
          </>
        )}
        {tab === 'Connect MCP' && (
          <div className="space-y-3">
            <h3 className="flex gap-2 font-semibold">
              <Terminal className="size-4" />
              Local Codex connection
            </h3>
            <ol className="list-decimal space-y-1 pl-5">
              <li>Install touchgrass-mcp and open the private tunnel to the developer listener.</li>
              <li>
                Save the one-time grant to ~/.config/touchgrass/grant with mode 0600. Use a private directory
                with mode 0700.
              </li>
              <li>
                Run the connection check below, then register the client. Refresh Grants to confirm last use.
              </li>
            </ol>
            <pre className="overflow-auto rounded-md bg-muted p-3">
              touchgrass-mcp --check{'\n'}codex mcp add touchgrass -- touchgrass-mcp
            </pre>
            <p>
              Forward the private socket with your authorized SSH host. Use{' '}
              <code>ssh -N -L ~/.config/touchgrass/tools.sock:127.0.0.1:8100 HOST</code> only after creating
              the private directory.
            </p>
            <p>
              For a connection error, check tools.sock and the tunnel. For a denial, verify scope and expiry
              before retrying. Never paste credentials into chat.
            </p>
          </div>
        )}
        {tab === 'Requests' && (
          <>
            <p className="text-muted-foreground">
              A second operator records the external change. Verify the new inventory and the affected
              operation before marking it verified.
            </p>
            {!changes.length && <p>No configuration requests.</p>}
            {changes.map((c) => (
              <div key={c.ID} className="space-y-2 border-t pt-3">
                <p className="font-medium">
                  {c.Service} · {c.Operation} {c.Name} · {c.State}
                </p>
                <p>
                  {c.Subject} · {c.Environment} · {c.Classification} ·{' '}
                  {c.Phase === 'build' ? 'Rebuild' : 'Restart'} · {c.Reason}
                </p>
                <p>
                  Owner {data.services[c.Service]?.Owner ?? 'unknown'} · Requested revision {c.Revision} →
                  current {data.services[c.Service]?.Revision ?? 'unknown'} · {c.ID}
                </p>
                {c.Evidence && <p>Evidence {c.Evidence}</p>}
                <div className="flex flex-wrap gap-2">
                  {next[c.State]?.map((n) => (
                    <Button
                      disabled={working}
                      key={n}
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        const evidence = window.prompt(
                          'Enter a review or verification reference only. No values or URLs.',
                        );
                        if (evidence)
                          void act(
                            '/changes/' + c.ID + '/review',
                            { Next: n, Evidence: evidence },
                            'Record ' +
                              n +
                              ' for ' +
                              c.Name +
                              ' on ' +
                              c.Service +
                              '? This only updates the request.',
                          );
                      }}
                    >
                      Record {n.replace('_', ' ')}
                    </Button>
                  ))}
                </div>
              </div>
            ))}
          </>
        )}
        {tab === 'History' && (
          <div className="max-h-80 overflow-auto">
            <p className="mb-2 text-muted-foreground">Latest 100 actions across all developer grants</p>
            {!data.history.length && <p>No activity yet.</p>}
            {data.history.map((h) => (
              <p key={h.Request + h.Result} className="border-t py-2">
                {moment(h.At)} · {h.Actor} · {h.Action} · {h.Target || h.GrantID} · {h.Result} · {h.Count}{' '}
                results
              </p>
            ))}
          </div>
        )}
        <Dialog
          open={!!token}
          onOpenChange={(open) => {
            if (!open) setToken('');
          }}
        >
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Pair your MCP client</DialogTitle>
              <DialogDescription>
                This credential appears once. Save it privately before closing. Keep it out of chat, shell
                history and source control.
              </DialogDescription>
            </DialogHeader>
            <textarea
              aria-label="One-time credential"
              className={field}
              readOnly
              value={token}
              onFocus={(e) => e.target.select()}
            />
            <Button onClick={() => setToken('')}>I saved the grant</Button>
          </DialogContent>
        </Dialog>
      </CardContent>
    </Card>
  );
}
