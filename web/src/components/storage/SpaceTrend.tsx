import { useId } from 'react';
import { Area, AreaChart, CartesianGrid, ReferenceLine, Tooltip, XAxis, YAxis } from 'recharts';

import { ChartContainer } from '@/components/ui/chart';
import type { StorageCapacity } from '@/lib/api';
import { formatBinaryBytes } from '@/lib/format';

export default function SpaceTrend({ data }: { data: StorageCapacity }) {
  const id = useId();
  const points = data.history.map(point => ({ at: Date.parse(point.sampled_at), free: point.free_bytes }));
  const first = points[0];
  const last = points[points.length - 1];
  // Hour buckets with no measurement should break the line.
  const hour = 3600000;
  const series: { at: number; free: number | null }[] = [];
  points.forEach((point, index) => {
    const prev = points[index - 1];
    if (prev && Math.floor(point.at / hour) - Math.floor(prev.at / hour) > 1) {
      series.push({ at: (prev.at + point.at) / 2, free: null });
    }
    series.push(point);
  });
  const axisDate = new Intl.DateTimeFormat(undefined, last.at - first.at >= 86400000
    ? { month: 'short', day: 'numeric' } : { hour: '2-digit', minute: '2-digit' });
  // One labeled tick per day (or time) even when several samples share it.
  const ticks = new Map<string, number>();
  for (const { at } of points) {
    const label = axisDate.format(at);
    if (!ticks.has(label) || at === last.at) ticks.set(label, at);
  }
  return (
    <ChartContainer
      config={{ free: { label: 'Available', color: 'var(--chart-1)' } }}
      className="aspect-auto h-32 w-full min-w-0 [&_.recharts-cartesian-axis-tick-value]:fill-foreground!"
      aria-label={`Free disk space from ${formatBinaryBytes(first.free)} to ${formatBinaryBytes(last.free)} across ${points.length} samples`}
      role="group"
    >
      <AreaChart data={series} margin={{ top: 8, right: 8, left: 0, bottom: 0 }}>
        <defs>
          <linearGradient id={id} x1="0" x2="0" y1="0" y2="1">
            <stop offset="0%" stopColor="var(--color-free)" stopOpacity={0.32} />
            <stop offset="100%" stopColor="var(--color-free)" stopOpacity={0.02} />
          </linearGradient>
        </defs>
        <CartesianGrid vertical={false} strokeDasharray="3 4" />
        <XAxis dataKey="at" type="number" domain={['dataMin', 'dataMax']} tickFormatter={at => axisDate.format(at)}
          ticks={[...ticks.values()]} axisLine={false} tickLine={false} minTickGap={18} height={22} interval="preserveStartEnd" />
        <YAxis width={70} tickFormatter={formatBinaryBytes} axisLine={false} tickLine={false} tickCount={4} domain={['auto', 'auto']} />
        <Tooltip labelFormatter={at => new Date(Number(at)).toLocaleString()} formatter={value => [formatBinaryBytes(Number(value)), 'Available']}
          contentStyle={{ background: 'var(--popover)', color: 'var(--popover-foreground)', border: '1px solid var(--border)', borderRadius: 8 }} />
        <Area dataKey="free" stroke="var(--color-free)" strokeWidth={2} fill={`url(#${id})`} dot={series.length > points.length || points.length < 8 ? { r: 2 } : false} isAnimationActive={false} />
        {data.floor_bytes != null && (
          <ReferenceLine y={data.floor_bytes} stroke="var(--chart-4)" strokeDasharray="5 3" ifOverflow="extendDomain" />
        )}
      </AreaChart>
    </ChartContainer>
  );
}
