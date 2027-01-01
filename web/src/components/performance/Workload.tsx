import type { WorkloadReport } from '@/lib/api.ts';

export default function Workload({ data }: { data: WorkloadReport }) {
  const total = data.workerCpuMs + data.jobCpuMs;
  const seconds = (ms: number) => (ms / 1000).toFixed(1) + ' s';
  return (
    <div className="space-y-3 text-sm tabular-nums">
      <p className="text-muted-foreground">
        {data.lines.toLocaleString()} retained log lines checked.
        {data.partial && ' The scan reached its limit. Narrow the window for better coverage.'}
      </p>
      {data.runtimeSamples > 0 && data.jobs > 0 && total > 0 && (
        <div>
          <div className="mb-1 flex flex-wrap justify-between gap-2">
            <span>Parent CPU · {seconds(data.workerCpuMs)}</span>
            <span>Child CPU · {seconds(data.jobCpuMs)} ({Math.round(data.jobCpuMs * 100 / total)}%)</span>
          </div>
          <div className="bg-muted h-2 overflow-hidden rounded-full" aria-hidden>
            <div className="bg-primary h-full" style={{ width: data.workerCpuMs * 100 / total + '%' }} />
          </div>
        </div>
      )}
      {data.runtimeSamples > 0 && <p>Parent · {data.runtimeSamples} reports · {seconds(data.workerCpuMs)} CPU · {data.maxRssMiB} MiB peak resident memory · {data.maxLagMs} ms peak timer delay</p>}
      {data.jobs > 0 && <p>{data.jobs} completed child jobs · {seconds(data.jobWallMs / data.jobs)} mean duration · {data.jobPeakMiB} MiB peak child memory · highest CPU {seconds(data.maxJobCpuMs)}{data.peakAt && ' ending ' + new Date(data.peakAt).toLocaleString()}</p>}
      {data.queueSamples > 0 && <p>Queue delay · {data.maxQueueMs} ms maximum across {data.queueSamples} observations</p>}
      {data.http > 0 && <p>{data.http} HTTP log records · {data.errors} server errors · {data.timed > 0 ? data.timed + ' timed, slowest ' + data.maxResponseMs.toFixed(1) + ' ms' : 'No duration recorded'}</p>}
      {!data.jobs && !data.runtimeSamples && !data.http && !data.queueSamples && <p>No recognized workload records in the scanned lines.</p>}
      <p className="text-muted-foreground text-xs">Logged observations only. Jobs may span the window. Other processes can contribute to container CPU. Slow-request logs can overrepresent slow traffic.</p>
    </div>
  );
}
