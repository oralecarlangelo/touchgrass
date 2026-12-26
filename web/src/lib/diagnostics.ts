import type { Notification } from './api.ts';
import { formatBytes } from './format.ts';

export function isDiagnosticTarget(id: string): boolean {
  return /^(?:[a-f0-9]{64}|host:(?:docker|containerd|touchgrass))$/.test(id);
}

export function diagnosticHref(item: Pick<Notification, 'kind' | 'body' | 'created_at'>): string | null {
  const target = /(?:^|\n)Target: (.+)$/.exec(item.body)?.[1];
  if (item.kind !== 'resource' || !target || !isDiagnosticTarget(target)) return null;
  return `#/fleet?${new URLSearchParams({ diagnostics: target, at: item.created_at })}`;
}

export const bytes = (n: number | null) => n === null ? '—' : formatBytes(Math.round(n));
export function growth(n: number | null): string {
  if (n == null) return '—';
  return (n === 0 ? '' : n > 0 ? '+' : '−') + bytes(Math.abs(n));
}
export const writes = (n: number | null) => n === null ? '—' : `${bytes(n)}/s`;
export const cpu = (n: number | null) => n === null ? '—' : `${n.toFixed(1)}%`;
export const stale = (at: string) => !(Date.now() - Date.parse(at) < 150_000);
