import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import type { ImageSummary } from '@/lib/api.ts';
import { formatBytes } from '@/lib/format.ts';

function SummaryCard({ title, value, hint }: { title: string; value: string | null; hint?: string }) {
  return (
    <Card>
      <CardHeader className="pb-2">
        <CardTitle className="text-sm font-medium">{title}</CardTitle>
      </CardHeader>
      <CardContent>
        {value === null ? <Skeleton className="h-8 w-20" /> : <p className="text-2xl font-semibold">{value}</p>}
        {hint !== undefined && <p className="text-muted-foreground mt-1 text-xs">{hint}</p>}
      </CardContent>
    </Card>
  );
}

export default function ImageSummaryCards({ summary, hasSample }: { summary: ImageSummary | null; hasSample: boolean }) {
  const show = (text: (s: ImageSummary) => string) => (summary === null ? null : hasSample ? text(summary) : '—');
  return (
    <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
      <SummaryCard title="Images" value={show((s) => String(s.count))} />
      <SummaryCard title="Total size" value={show((s) => formatBytes(s.size_bytes))} hint="Shared parts are counted more than once." />
      <SummaryCard title="In use / not used" value={show((s) => `${s.in_use_count} / ${s.unused_count}`)} />
      <SummaryCard
        title="Leftovers"
        value={show((s) => `${s.dangling_count} · ${formatBytes(s.dangling_bytes)}`)}
        hint="Old image layers no longer named by anything."
      />
    </div>
  );
}
