import { useState } from 'react';
import { CartesianGrid, Line, LineChart, ReferenceLine, Tooltip, XAxis, YAxis } from 'recharts';

import { Button } from '@/components/ui/button';
import { ChartContainer } from '@/components/ui/chart';
import type { ResourceSample } from '@/lib/api.ts';
import { bytes, cpu, writes } from '@/lib/diagnostics.ts';
import { formatTime } from '@/lib/format.ts';

const series = [
  ['cpu', 'Host CPU', cpu], ['anon', 'Anonymous', bytes], ['cache', 'File cache', bytes],
  ['memory', 'Total memory', bytes], ['write_bps', 'Writes', writes],
] as const;

export default function ResourceTrends({ samples, incident }: { samples: ResourceSample[]; incident?: number }) {
  const [metric, setMetric] = useState<typeof series[number]>(series[0]);
  const [key, label, format] = metric;
  const last = samples[samples.length - 1];
  const points = samples.flatMap((s, index) => {
    const t = Date.parse(s.at);
    const point = { t, value: s[key] };
    // Represent missing intervals explicitly instead of connecting across collector gaps.
    return index && t - Date.parse(samples[index - 1].at) > 150_000
      ? [{ t: t - 60_000, value: null }, point] : [point];
  });
  return (
    <div className="space-y-3">
      <div className="grid grid-cols-2 gap-2 lg:grid-cols-5" role="group" aria-label="Resource trend">
        {series.map((item) => <Button key={item[0]} variant="outline" aria-pressed={key === item[0]}
          className="h-auto flex-col items-start py-2 aria-pressed:border-primary aria-pressed:bg-primary/5"
          onClick={() => setMetric(item)}>
          <span className="text-muted-foreground text-xs">{item[1]}</span>
          <span className="font-mono text-base">{item[2](last[item[0]])}</span>
        </Button>)}
      </div>
      {points.some((point) => point.value !== null) ? (
        <ChartContainer config={{}} className="h-44 w-full" aria-label={`${label} trend`}>
          <LineChart data={points} margin={{ top: 6, right: 16 }}>
            <CartesianGrid vertical={false} />
            <XAxis dataKey="t" type="number" domain={['dataMin', 'dataMax']} minTickGap={48}
              tickFormatter={(v) => new Date(v).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })} />
            <YAxis width={84} tickFormatter={format} />
            <Tooltip contentStyle={{ backgroundColor: 'var(--card)', borderRadius: 8 }} labelFormatter={(v) => new Date(Number(v)).toLocaleString()}
              formatter={(v) => [format(Number(v)), label]} />
            {incident && <ReferenceLine x={incident} stroke="var(--destructive)" strokeDasharray="4 4" />}
            <Line dataKey="value" type="linear" stroke="var(--chart-1)" strokeWidth={2} isAnimationActive={false}
              dot={points.length < 12} />
          </LineChart>
        </ChartContainer>
      ) : <p>{label} unavailable for this window.</p>}
      <p className="text-muted-foreground text-xs">
        Memory limit {bytes(last.limit)} · OOM events {last.oom ?? '—'} · {samples.length} samples · {formatTime(samples[0].at)} – {formatTime(last.at)}
      </p>
      <p className="text-muted-foreground text-xs">
        Anonymous memory growth can indicate retention. A heap investigation is needed to confirm a leak.
        Writes measure storage activity and may include buffered I/O.
      </p>
    </div>
  );
}
