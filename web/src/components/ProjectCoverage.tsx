import { ChevronDown, ChevronRight } from 'lucide-react';
import { useRef, useState } from 'react';

import { Input } from '@/components/ui/input';
import { Badge } from '@/components/ui/badge';
import type { FleetCoverage, ProjectCoverage } from '@/lib/api.ts';
import { formatTime } from '@/lib/format.ts';

interface Props {
  coverage: FleetCoverage;
  retained: boolean;
  onSelect: (project: string) => void;
}

type Counts = Omit<ProjectCoverage, 'project'>;

function CountsLine({ counts }: { counts: Counts }) {
  const running = counts.recent + counts.stale + counts.missing;
  return (
    <span className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs tabular-nums">
      {running > 0 && <span>{counts.recent}/{running} running with recent samples</span>}
      {counts.stale > 0 && <Badge variant="destructive">{counts.stale} stale</Badge>}
      {counts.missing > 0 && <Badge variant="destructive">{counts.missing} without samples</Badge>}
      {counts.absent > 0 && <Badge variant="destructive">{counts.absent} absent</Badge>}
      {counts.stopped > 0 && <Badge variant="secondary">{counts.stopped} stopped</Badge>}
      <span className="text-muted-foreground">{counts.managed} managed</span>
    </span>
  );
}

export default function ProjectCoveragePanel({ coverage, retained, onSelect }: Props) {
  const summary = useRef<HTMLElement>(null);
  const { projects } = coverage;
  const [search, setSearch] = useState('');
  const matching = projects.filter((p) =>
    (p.project || 'Standalone containers').toLowerCase().includes(search.trim().toLowerCase()));
  const total = projects.reduce<Counts>((sum, p) => ({
    recent: sum.recent + p.recent,
    stale: sum.stale + p.stale,
    missing: sum.missing + p.missing,
    stopped: sum.stopped + p.stopped,
    absent: sum.absent + p.absent,
    managed: sum.managed + p.managed,
  }), { recent: 0, stale: 0, missing: 0, stopped: 0, absent: 0, managed: 0 });
  const standalone = projects.some((p) => p.project === '');
  const count = projects.length - Number(standalone);

  if (projects.length === 0) return null;

  return (
    <details className="group mb-4 rounded-lg border">
      <summary ref={summary} className="flex cursor-pointer list-none items-center gap-3 p-3 [&::-webkit-details-marker]:hidden">
        <span className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-2">
          <span>
            <span className="block text-sm font-medium">Project coverage</span>
            <span className="text-muted-foreground text-xs">
              {count} Compose {count === 1 ? 'project' : 'projects'}{standalone && ' + standalone'}
              {' · '}{retained ? 'Last known' : 'Checked'} <time dateTime={coverage.as_of}>{formatTime(coverage.as_of)}</time>
            </span>
          </span>
          <CountsLine counts={total} />
        </span>
        <ChevronDown aria-hidden className="size-4 shrink-0 group-open:rotate-180" />
      </summary>
      <p className="text-muted-foreground px-3 pb-3 text-xs">
        All pages on this Docker host. Samples include CPU and memory from the last 90 seconds.
        Management is separate from monitoring.
      </p>
      <div className="px-3 pb-3">
        <Input aria-label="Search projects" placeholder="Search projects" value={search}
          onChange={(event) => setSearch(event.target.value)} />
      </div>
      <div className="max-h-80 divide-y overflow-auto border-t">
        {matching.length === 0 && <p className="text-muted-foreground p-3 text-sm">No matching projects.</p>}
        {matching.map((p) => (
          <button type="button" key={p.project} className="hover:bg-muted flex w-full items-center gap-3 px-3 py-2.5 text-left focus-visible:outline-offset-[-2px]"
            onClick={(event) => {
              setSearch('');
              onSelect(p.project);
              const details = event.currentTarget.closest('details');
              if (details) details.open = false;
              summary.current?.focus();
            }}>
            <span className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-2">
              <span className="break-all text-sm font-medium">{p.project || 'Standalone containers'}</span>
              <CountsLine counts={p} />
            </span>
            <ChevronRight aria-hidden className="text-muted-foreground size-4 shrink-0" />
          </button>
        ))}
      </div>
    </details>
  );
}
