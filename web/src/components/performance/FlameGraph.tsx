import { useMemo, useState } from 'react';

import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import type { ProfileStack } from '@/lib/api.ts';

interface Frame {
  name: string;
  count: number;
  children: Map<string, Frame>;
}

function buildTree(stacks: ProfileStack[]) {
  const root: Frame = { name: 'All stacks', count: 0, children: new Map() };
  let truncated = stacks.length > 4096;
  let nodes = 0;
  let unresolved = 0;
  for (const stack of stacks.slice(0, 4096)) {
    if (!Number.isSafeInteger(stack.count) || stack.count <= 0 || !stack.frames.length) continue;
    let node = root;
    node.count += stack.count;
    for (const frame of stack.frames.slice(0, 64)) {
      const name = frame.slice(0, 256) || '[unknown]';
      let child = node.children.get(name);
      if (!child) {
        if (nodes >= 4096) {
          truncated = true;
          break;
        }
        child = { name, count: 0, children: new Map() };
        node.children.set(name, child);
        nodes++;
      }
      child.count += stack.count;
      node = child;
    }
    if (stack.frames.length > 64) truncated = true;
    if (stack.frames.includes('[unknown]')) unresolved += stack.count;
  }
  return { root, unresolved, truncated };
}

function layout(root: Frame, synthetic: boolean) {
  const bars: { frame: Frame; depth: number; left: number }[] = [];
  const counts = new Map<string, { name: string; inclusive: number; self: number }>();
  const path = new Set<string>();
  let height = 0;
  function visit(frame: Frame, left: number, depth: number) {
    height = Math.max(height, depth + 1);
    bars.push({ frame, depth, left });
    const { name, count } = frame;
    const row = counts.get(name) ?? { name, inclusive: 0, self: 0 };
    const recursive = path.has(name);
    if (!recursive) row.inclusive += count;
    row.self += count;
    counts.set(name, row);
    path.add(name);
    for (const child of [...frame.children.values()].sort((a, b) => b.count - a.count)) {
      row.self -= child.count;
      visit(child, left, depth + 1);
      left += child.count;
    }
    if (!recursive) path.delete(name);
  }
  if (synthetic) {
    let left = 0;
    for (const child of root.children.values()) {
      visit(child, left, 0);
      left += child.count;
    }
  } else visit(root, 0, 0);
  return { bars, height, rows: [...counts.values()].sort((a, b) => b.self - a.self || b.inclusive - a.inclusive) };
}

function family(name: string) {
  if (name === '[unknown]') return 'Unresolved';
  if (/^(v8::|node::|runtime\.)/.test(name)) return 'Runtime';
  if (/^(JS:|LazyCompile:|Function:)/.test(name)) return 'JavaScript';
  return 'Other symbol';
}

export default function FlameGraph({ stacks }: { stacks: ProfileStack[] }) {
  const { root, unresolved, truncated } = useMemo(() => buildTree(stacks), [stacks]);
  const [zoom, setZoom] = useState<Frame | null>(null);
  const [filter, setFilter] = useState('');
  const focus = zoom ?? root;
  const { bars, height, rows } = useMemo(() => layout(focus, !zoom), [focus, zoom]);
  if (!root.count) return <p>No CPU samples were recorded.</p>;
  const matches = (name: string) => name.toLowerCase().includes(filter.trim().toLowerCase());
  const visible = rows.filter((row) => matches(row.name));
  return (
    <div className="min-w-0 space-y-3" role="group" aria-label="CPU stacks"
      onKeyDown={(event) => { if (event.key === 'Escape') setZoom(null); }}>
      <div className="flex flex-wrap items-center gap-2">
        <Input type="search" className="w-52" aria-label="Search functions" placeholder="Search functions"
          value={filter} onChange={(event) => setFilter(event.target.value)} />
        <Button variant="outline" size="sm" disabled={!zoom} onClick={() => setZoom(null)}>Reset zoom</Button>
        <p className="text-muted-foreground text-xs" aria-live="polite">
          {focus.count} of {root.count} samples · {(100 * unresolved / root.count).toFixed(1)}% unresolved stacks
        </p>
      </div>
      {root.count < 100 && <p className="text-amber-700 dark:text-amber-300">Few samples. Relative widths may be noisy.</p>}
      {unresolved > 0.2 * root.count && <p>Symbol coverage is limited. Some functions could not be identified.</p>}
      {truncated && <p role="status">Graph truncated for display. Counts may be incomplete.</p>}
      <p className="text-muted-foreground text-xs">
        Width shows CPU sample share. Callers sit beneath their callees. Select a frame to zoom or press Escape to reset.
      </p>
      <div className="overflow-auto rounded-md border bg-muted/30 p-1">
        <div className="relative min-w-96" style={{ height: height * 26 }}>
          {bars.map(({ frame, depth, left }, i) => {
            const width = 100 * frame.count / focus.count;
            const description = `${frame.name} · ${frame.count} samples · ${width.toFixed(1)}%`;
            return (
              <button key={i} type="button" title={description} aria-label={`Zoom into ${description}`}
                onClick={() => setZoom(frame)}
                className={`absolute h-[26px] truncate rounded-sm border border-background text-left font-mono text-xs text-stone-950 hover:brightness-110 focus-visible:z-10 focus-visible:outline-2 focus-visible:outline-foreground ${!matches(frame.name) ? 'opacity-35' : ''}`}
                style={{ bottom: depth * 26, left: `${100 * left / focus.count}%`, width: `${width}%`,
                  backgroundColor: frame.name === '[unknown]' ? '#cbd5e1' : `hsl(${44 - Math.round(width * 0.32)} 92% 73%)` }}>
                <span className="px-1.5">{frame.name}</span>
              </button>
            );
          })}
        </div>
      </div>
      <div className="max-h-80 overflow-auto rounded-md border">
        <table aria-label="Functions ranked by self samples" className="w-full text-right text-xs tabular-nums">
          <thead className="sticky top-0 bg-muted"><tr>
            <th className="p-2 text-left">Function</th><th className="p-2">Self</th><th className="p-2">Inclusive</th>
          </tr></thead>
          <tbody className="divide-y">
            {visible.map((row) => <tr key={row.name}>
              <th scope="row" className="break-all p-2 text-left font-mono font-normal">
                {row.name} <span className="text-muted-foreground font-sans">{family(row.name)}</span>
              </th>
              <td className="p-2">{row.self}</td><td className="p-2">{row.inclusive}</td>
            </tr>)}
          </tbody>
        </table>
        {!visible.length && <p className="p-3 text-sm">No functions match.</p>}
      </div>
    </div>
  );
}
