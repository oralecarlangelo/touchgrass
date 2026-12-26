import { useCallback, useEffect, useState } from 'react';

import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import { cancelProfile, captureProfile, fetchProfileStatus, fetchResourceHistory, isUnauthorized, type CPUProfile } from '@/lib/api.ts';
import { stale } from '@/lib/diagnostics.ts';
import { formatTime } from '@/lib/format.ts';
import { usePanelRead } from '@/lib/use-panel-read.ts';
import ErrorState from '../ErrorState.tsx';
import FlameGraph from './FlameGraph.tsx';
import ProcessRanking from './ProcessRanking.tsx';
import ResourceTrends from './ResourceTrends.tsx';

interface TargetProps {
  id: string;
  canProfile?: boolean;
  stopped?: boolean;
  incident?: number;
  onUnauthorized: () => void;
}

export default function TargetDiagnostics({ id, canProfile, stopped, incident, onUnauthorized }: TargetProps) {
  const [started, setStarted] = useState<CPUProfile | null>(null);
  const [pollError, setPollError] = useState('');
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState('');
  const [selected, setSelected] = useState('');
  const historical = incident !== undefined;
  const read = useCallback((signal: AbortSignal) => fetchResourceHistory(id, signal, historical), [id, historical]);
  const { data, loading, error, retry } = usePanelRead(`${id}:${!!canProfile}`, read, 0, onUnauthorized);
  const history = data?.profiles ?? [];
  const profiles = !canProfile ? []
    : started && !history.some((p) => p.id === started.id) ? [started, ...history] : history;
  const running = profiles.find((profile) => profile.state === 'running');
  useEffect(() => {
    if (historical || !running || error || pollError || loading || pending) return;
    const controller = new AbortController();
    const { signal } = controller;
    const check = async () => {
      try {
        const status = await fetchProfileStatus(id, signal);
        if (signal.aborted) return;
        if (status.profiles?.some((p) => p.id === running.id && p.state === 'running')) {
          timer = window.setTimeout(check, 3000);
        } else {
          setStarted(null);
          retry();
        }
      } catch (err) {
        if (signal.aborted) return;
        if (isUnauthorized(err)) onUnauthorized();
        else setPollError(err instanceof Error ? err.message : 'Capture status unavailable.');
      }
    };
    let timer = window.setTimeout(check, 3000);
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [id, historical, running, error, pollError, loading, pending, retry, onUnauthorized]);

  if (error || pollError) return <ErrorState title="Diagnostics unavailable" message={error || pollError}
    onRetry={() => { setPollError(''); setStarted(null); retry(); }} />;
  if (!data) return <Skeleton className="h-64" aria-label="Reading diagnostic history" />;
  const samples = [...(data.samples ?? [])].sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
  const windowSamples = historical ? samples.filter((s) => {
    const distance = Date.parse(s.at) - incident;
    return distance >= -60 * 60_000 && distance <= 0;
  }) : samples;
  const target = windowSamples[windowSamples.length - 1];
  const current = windowSamples.filter((s) => s.generation === target?.generation);
  const inWindow = profiles.filter((p) => !historical || (
    p.generation === target?.generation && Math.abs(Date.parse(p.started_at) - incident) <= 15 * 60_000
  ));
  const profile = inWindow.find((p) => p.id === selected) ?? inWindow.find((p) => p.generation === target?.generation) ?? inWindow[0];
  const live = target && !stopped && !historical && !stale(target.at) && !!target.generation;
  const enabled = canProfile && live && data.ready;
  const mutate = async () => {
    if (pending || !canProfile || historical || (!running && !enabled)) return;
    setPending(true);
    setFailure('');
    try {
      if (running) {
        await cancelProfile(id, running.id);
        setStarted(null);
        retry();
      } else {
        const job = await captureProfile(id, target.generation);
        setSelected(job.id);
        if (job.state === 'running') setStarted(job);
        else retry();
      }
    } catch (err) {
      if (isUnauthorized(err)) onUnauthorized();
      else setFailure(err instanceof Error ? err.message : 'Unable to change capture.');
    } finally {
      setPending(false);
    }
  };
  return (
    <div className="min-w-0 space-y-4 text-sm">
      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <CardTitle className="break-all">{target?.name || id}</CardTitle>
            <Button variant="outline" size="sm" disabled={loading || pending || !!running} onClick={retry}>Refresh</Button>
          </div>
          <CardDescription>
            {historical ? <>Hour before the alert at {formatTime(new Date(incident).toISOString())} · <a className="underline"
              href={`#/fleet?diagnostics=${encodeURIComponent(id)}`}>View live target</a></> :
              'Last 24 hours · Latest generation'}
            {target && <span className="ml-2 font-mono">{target.generation.slice(0, 16)}</span>}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {target && !historical && !live && <p role="status">Stale sample. The target may have stopped or been replaced.</p>}
          {target ? <ResourceTrends samples={current} incident={incident} /> :
            <p>No samples available in this window. Check retention, host coverage and collector settings.</p>}
          {canProfile && live && <ProcessRanking key={target.generation} target={target} onUnauthorized={onUnauthorized} />}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <CardTitle>CPU flame graph</CardTitle>
            {canProfile && !historical && <Button disabled={pending || loading || (!running && !enabled)}
              variant={running ? 'outline' : 'default'} onClick={() => void mutate()}>
              {pending ? 'Working…' : running ? 'Cancel capture' : 'Capture CPU for 15 seconds'}
            </Button>}
          </div>
          <CardDescription>
            {!canProfile ? 'Host management access is required to view and capture profiles.'
              : historical ? 'Captures within 15 minutes of the alert.' : stopped ? 'This target has stopped.'
              : running ? 'Recording CPU samples…' : data.ready && live ? 'Profiler ready. CPU samples exclude blocked time.'
                : data.reason || 'Waiting for an eligible target and profiling helper.'}
          </CardDescription>
        </CardHeader>
        {canProfile && <CardContent className="space-y-3">
          {failure && <p role="alert" className="text-destructive">{failure}</p>}
          {inWindow.length > 0 && <div role="group" aria-label="Recent profiles" className="flex flex-wrap gap-2">
            {inWindow.map((p) => (
              <Button key={p.id} size="sm" variant={p === profile ? 'secondary' : 'outline'} aria-pressed={p === profile}
                onClick={() => setSelected(p.id)}>
                {formatTime(p.started_at)} · {p.state}
              </Button>
            ))}
          </div>}
          {!profile ? <p className="text-muted-foreground">No profile recorded for this window.</p> :
            <>
              {target && profile.generation !== target.generation && <p role="status">This capture is from another generation.</p>}
              {profile.state === 'complete' ? <FlameGraph key={profile.id} stacks={profile.stacks ?? []} />
                : profile.state === 'running' ? <p role="status">Capture in progress. This view will update automatically.</p>
                  : <p role="status">Capture {profile.state}. {profile.reason}</p>}
            </>}
        </CardContent>}
      </Card>
    </div>
  );
}
