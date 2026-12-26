import { useCallback, useMemo, useRef, useState } from 'react';
import { ArrowLeft, ArrowRight, Bell, Check, CheckCheck, ChevronDown, GitBranch, Inbox, ShieldAlert } from 'lucide-react';
import { toast } from 'sonner';

import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { Skeleton } from '@/components/ui/skeleton';
import ErrorState from './ErrorState.tsx';
import type { Can } from '@/lib/access.ts';
import {
  fetchNotifications,
  isUnauthorized,
  markNotificationRead,
  markNotificationsRead,
  type Notification,
  type ServiceView,
} from '@/lib/api.ts';
import { diagnosticHref } from '@/lib/diagnostics.ts';
import { formatTime, timeAgo } from '@/lib/format.ts';
import { alertInvestigation, investigationHref } from '@/lib/investigation.ts';
import { notificationPresentation, notificationTypeLabel } from '@/lib/notification-presentation.ts';
import { notificationFindingID, severityLabel } from '@/lib/security.ts';
import { useLocationHash } from '@/lib/use-location-hash.ts';
import { usePanelRead } from '@/lib/use-panel-read.ts';

const pageSize = 20;

const severityStyles = {
  critical: 'border-red-200 bg-red-50 text-red-800 dark:border-red-900 dark:bg-red-950/50 dark:text-red-200',
  high: 'border-orange-200 bg-orange-50 text-orange-800 dark:border-orange-900 dark:bg-orange-950/50 dark:text-orange-200',
  medium: 'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-900 dark:bg-amber-950/50 dark:text-amber-200',
  low: 'border-border bg-muted text-muted-foreground',
};

const statusFilters = [
  { value: 'unread', label: 'Unread' },
  { value: 'all', label: 'All' },
  { value: 'read', label: 'Read' },
] as const;

const destinations = [
  { view: 'logs', label: 'Logs', capability: 'logs.read' },
  { view: 'issues', label: 'Issues', capability: 'issues.read' },
  { view: 'audit', label: 'Audit', capability: 'audit.read' },
] as const;

function focusSelectedAlert(row: HTMLLIElement | null): void {
  row?.focus();
}

function groupNotifications(items: Notification[]): Notification[][] {
  const bySignal = new Map<string, Notification[]>();

  for (const item of items) {
    const finding = item.kind === 'security' ? notificationFindingID(item.body) : null;
    const key = JSON.stringify([item.kind, item.service_id, finding ?? [item.title, item.body]]);
    const group = bySignal.get(key);
    if (group === undefined) bySignal.set(key, [item]);
    else group.push(item);
  }

  const unread = (group: Notification[]) => group.some((item) => item.read_at === null);
  return [...bySignal.values()].sort((a, b) => Number(unread(b)) - Number(unread(a)));
}

interface NotificationsProps {
  services: ServiceView[];
  can: Can;
  onUnauthorized: () => void;
  isAdmin: boolean;
  readRevision: number;
  onReadChange: () => void;
  onSelectSecurityFinding: (id: number) => void;
}

export default function NotificationsScreen(props: NotificationsProps) {
  const hash = useLocationHash('notifications');
  if (hash === null) return null;
  const alertId = new URLSearchParams(hash.split('?')[1]).get('alert');
  return <NotificationFeed key={alertId} {...props} alertId={alertId} />;
}

function NotificationFeed({
  services,
  can,
  alertId,
  onUnauthorized,
  isAdmin,
  readRevision,
  onReadChange,
  onSelectSecurityFinding,
}: NotificationsProps & { alertId: string | null }) {
  const [serviceId, setServiceId] = useState('all');
  const [kind, setKind] = useState('all');
  const [status, setStatus] = useState<'unread' | 'all' | 'read'>(alertId === null ? 'unread' : 'all');
  const [page, setPage] = useState(0);
  const [pending, setPending] = useState<number | 'all' | null>(null);
  const statusControl = useRef<HTMLDivElement>(null);

  const effectiveServiceId = serviceId === 'all' ? '' : serviceId;
  const readFeed = useCallback(
    (signal: AbortSignal) => fetchNotifications(effectiveServiceId, 100, signal),
    [effectiveServiceId],
  );
  const { data, error, loading, retry } = usePanelRead(effectiveServiceId, readFeed, readRevision, onUnauthorized);
  const notes = data?.notifications ?? null;
  const unread = data?.unread ?? 0;
  const linkedAlert = notes?.find((item) => String(item.id) === alertId);

  const kinds = useMemo(() => {
    const seen = new Set<string>();

    for (const item of notes ?? []) {
      seen.add(item.kind);
    }

    return [...seen].sort();
  }, [notes]);

  const filtered = useMemo(
    () =>
      (notes ?? []).filter(
        (item) =>
          item.id !== linkedAlert?.id && (kind === 'all' || item.kind === kind) &&
          (status === 'all' || (status === 'unread' ? item.read_at === null : item.read_at !== null)),
      ),
    [notes, kind, linkedAlert?.id, status],
  );

  const groups = useMemo(() => groupNotifications(filtered), [filtered]);
  const pageCount = Math.max(1, Math.ceil(groups.length / pageSize));
  const safePage = Math.min(page, pageCount - 1);
  const rows = groups.slice(safePage * pageSize, safePage * pageSize + pageSize);

  async function updateRead(target: number | 'all', trigger: HTMLButtonElement): Promise<void> {
    if (pending !== null || loading) return;
    const hadFocus = document.activeElement === trigger;
    setPending(target);
    try {
      if (target === 'all') {
        const result = await markNotificationsRead(effectiveServiceId);
        toast.success(result.marked > 0
          ? `Marked ${result.marked} notification${result.marked === 1 ? '' : 's'} as read.`
          : 'No unread notifications in this scope.');
      } else {
        await markNotificationRead(target);
        toast.success('Notification marked as read.');
      }

      if (hadFocus && (document.activeElement === trigger || document.activeElement === document.body)) {
        statusControl.current?.querySelector<HTMLButtonElement>('[aria-pressed="true"]')?.focus();
      }
      onReadChange();
    } catch (err) {
      if (isUnauthorized(err)) {
        onUnauthorized();
        return;
      }

      toast.error('Couldn’t mark notifications as read. Try again.');
    } finally {
      setPending(null);
    }
  }

  function notificationRow(item: Notification, linked = false) {
    const { title, description, severity, findingId } = notificationPresentation(item);
    const isUnread = item.read_at === null;
    const service = services.find(({ id }) => id === item.service_id)?.name || item.service_id;
    const Icon = item.kind === 'security' ? ShieldAlert : item.kind === 'deploy' ? GitBranch : Bell;
    const diagnostics = can('host.read') ? diagnosticHref(item) : null;
    const filters = alertInvestigation(item);
    const links = filters === null ? [] : destinations.filter(({ view, capability }) => filters.serviceId
      ? can(capability, filters.serviceId)
      : view === 'audit' && can('audit.read_all'));
    return (
      <li key={item.id} className={`flex items-start gap-3 px-3 py-3 sm:px-4 ${isUnread ? 'bg-primary/[.035]' : ''}`}
        tabIndex={linked ? -1 : undefined} ref={linked ? focusSelectedAlert : undefined}>
        <span className={`relative grid size-9 shrink-0 place-items-center rounded-lg ${severity === null ? 'bg-muted text-muted-foreground' : severityStyles[severity]}`}>
          <Icon className="size-4" aria-hidden="true" />
          {isUnread && <span className="absolute -top-0.5 -right-0.5 size-2.5 rounded-full border-2 border-card bg-primary" aria-hidden="true" />}
        </span>
        <div className="min-w-0 flex-1 space-y-1.5">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <p className={`text-sm leading-5 break-words ${isUnread ? 'font-semibold' : 'font-medium'}`}>{title}</p>
            {isUnread && <span className="sr-only">Unread</span>}
            {severity !== null && (
              <Badge variant="outline" className={severityStyles[severity]}>{severityLabel(severity)} at detection</Badge>
            )}
          </div>
          {description !== '' && <p className="text-muted-foreground text-sm leading-5 break-words">{description}</p>}
          <p className="text-muted-foreground flex flex-wrap items-center gap-x-2 text-xs leading-5">
            <span>{service || 'No service assigned'}</span>
            <span aria-hidden="true">·</span>
            <time dateTime={item.created_at} title={formatTime(item.created_at)}>{timeAgo(item.created_at)}</time>
          </p>
          {diagnostics && <a className="text-primary text-xs underline underline-offset-4" href={diagnostics}>
            View diagnostics at detection
          </a>}
          {(findingId !== null && can('security.read') || links.length > 0) && (
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
              {findingId !== null && can('security.read') && (
                <Button variant="link" size="sm" className="h-auto px-0 py-1 text-xs"
                  onClick={() => onSelectSecurityFinding(findingId)}>
                  View finding <ArrowRight aria-hidden="true" />
                </Button>
              )}
              {filters !== null && links.map(({ view, label }) => (
                <a className="text-primary py-1 font-medium underline underline-offset-4"
                  href={investigationHref(view, filters)} key={view}
                  title={`${label} from ${formatTime(filters.start)} to ${formatTime(filters.end)}`}>
                  {label}<span className="sr-only"> around the time of this notification</span>
                </a>
              ))}
            </div>
          )}
        </div>
        {isUnread && isAdmin && can('notifications.ack', item.service_id || undefined) && (
          <Button variant="ghost" size="sm" className="shrink-0" disabled={pending !== null || loading}
            aria-label="Mark as read" title="Mark as read"
            onClick={(event) => void updateRead(item.id, event.currentTarget)}>
            <Check aria-hidden="true" /><span className="hidden sm:inline">{pending === item.id ? 'Marking…' : 'Mark as read'}</span>
          </Button>
        )}
      </li>
    );
  }

  return (
    <div className="mx-auto w-full max-w-5xl space-y-4">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="flex flex-wrap items-center gap-2.5">
            <h1 className="text-2xl font-semibold tracking-tight">Notifications</h1>
            {notes !== null && <Badge variant="secondary" className="tabular-nums" aria-live="polite">{unread} unread</Badge>}
          </div>
          <p className="text-muted-foreground mt-1 text-sm">Review security and deployment alerts. Read status is shared with your team.</p>
        </div>
        {isAdmin && can('notifications.ack', effectiveServiceId || undefined) && (
          <Button variant="outline" disabled={unread === 0 || pending !== null || loading}
            onClick={(event) => void updateRead('all', event.currentTarget)}>
            <CheckCheck aria-hidden="true" />
            {pending === 'all' ? 'Marking…' : effectiveServiceId === '' ? 'Mark all as read' : 'Mark service as read'}
          </Button>
        )}
      </header>

      <div className="flex flex-wrap items-center justify-between gap-2 border-b pb-3">
        <div ref={statusControl} role="group" aria-label="Read status" className="flex gap-0.5 rounded-lg bg-muted p-1">
          {statusFilters.map(({ value, label }) => (
            <Button key={value} size="sm" variant="ghost" aria-pressed={status === value}
              className="aria-pressed:bg-background aria-pressed:font-semibold aria-pressed:shadow-xs"
              onClick={() => { setStatus(value); setPage(0); }}>
              {label}
            </Button>
          ))}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Select
            value={serviceId}
            onValueChange={(value) => {
              setServiceId(value);
              setPage(0);
            }}
          >
            <SelectTrigger className="w-40 sm:w-48" aria-label="Service filter">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All services</SelectItem>
              {services.map((service) => (
                <SelectItem key={service.id} value={service.id}>
                  {service.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select
            value={kind}
            onValueChange={(value) => {
              setKind(value);
              setPage(0);
            }}
          >
            <SelectTrigger className="w-36" aria-label="Notification type">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All types</SelectItem>
              {kinds.map((value) => (
                <SelectItem key={value} value={value}>
                  {notificationTypeLabel(value)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>
      {kind !== 'all' && isAdmin && unread > 0 && (
        <p className="text-muted-foreground text-xs">Bulk mark as read applies to all notification types in the selected service scope.</p>
      )}

      {error && <ErrorState title="Couldn't load notifications" message={error} onRetry={retry} />}
      {alertId !== null && notes !== null && (
        <Card>
          <CardContent className="px-0 py-1">
            {linkedAlert === undefined ? (
              <p className="text-muted-foreground px-4 py-3 text-sm">This notification is outside the recent inbox or is no longer available.</p>
            ) : <ul>{notificationRow(linkedAlert, true)}</ul>}
            <a className="text-primary mx-4 mb-2 inline-flex items-center gap-1 text-sm font-medium underline underline-offset-4" href="#/notifications">
              <ArrowLeft className="size-3.5" aria-hidden="true" /> Back to inbox
            </a>
          </CardContent>
        </Card>
      )}
      {notes === null ? !error && (
        <div className="space-y-2" aria-label="Loading notifications">
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-16 w-full" />
        </div>
      ) : (
        <Card className="overflow-hidden py-0">
          <CardContent className="p-0">
            {rows.length === 0 ? (
              <div className="flex flex-col items-center gap-2 px-4 py-10 text-center">
                <span className="bg-muted text-muted-foreground grid size-10 place-items-center rounded-lg">
                  <Inbox className="size-5" aria-hidden="true" />
                </span>
                <p className="text-sm font-semibold">{status === 'unread' ? 'No unread notifications' : status === 'read' ? 'No read notifications' : 'No notifications'}</p>
                <p className="text-muted-foreground text-sm">
                  {serviceId !== 'all' || kind !== 'all' ? 'Try a different service or notification type.'
                    : status === 'unread' && unread > 0 ? 'Older unread notifications are outside the recent inbox.'
                    : status === 'unread' && notes.length > 0 ? 'Read items are available in All or Read.'
                    : 'Notifications will appear here as they are recorded.'}
                </p>
              </div>
            ) : (
              <ul className="divide-y divide-border">
                {rows.map((group) => {
                  const newest = group[0];
                  if (group.length === 1) return notificationRow(newest);

                  const oldest = group[group.length - 1];
                  const unreadCount = group.filter((item) => item.read_at === null).length;
                  return (
                    <li key={newest.id}>
                      <details className="group/notification">
                        <summary className="flex cursor-pointer list-none items-start gap-3 px-3 py-3 hover:bg-muted/50 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring sm:px-4 [&::-webkit-details-marker]:hidden">
                          <span className="bg-muted text-muted-foreground grid size-9 shrink-0 place-items-center rounded-lg">
                            {newest.kind === 'deploy' ? <GitBranch className="size-4" aria-hidden="true" /> : <Bell className="size-4" aria-hidden="true" />}
                          </span>
                          <span className="min-w-0 flex-1">
                            <span className="flex flex-wrap items-center gap-2 text-sm font-semibold">
                              {notificationPresentation(newest).title}
                              <Badge variant="secondary">{group.length} alerts</Badge>
                              {unreadCount > 0 && <Badge variant="outline">{unreadCount} unread</Badge>}
                            </span>
                            <span className="text-muted-foreground mt-1 block text-xs leading-5">
                              {newest.service_id && `${services.find(({ id }) => id === newest.service_id)?.name || newest.service_id} · `}
                              First shown {timeAgo(oldest.created_at)} · Latest {timeAgo(newest.created_at)}
                            </span>
                          </span>
                          <ChevronDown className="text-muted-foreground mt-2 size-4 shrink-0 group-open/notification:rotate-180" aria-hidden="true" />
                        </summary>
                        <ul className="divide-y divide-border border-t">
                          {group.map((item) => notificationRow(item))}
                        </ul>
                      </details>
                    </li>
                  );
                })}
              </ul>
            )}
          </CardContent>
        </Card>
      )}

      {notes !== null && <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
        <p className="text-muted-foreground">
          {filtered.length} recent notification{filtered.length === 1 ? '' : 's'}
        </p>
        {pageCount > 1 && <nav className="flex items-center gap-2" aria-label="Notification pages">
          <Button variant="outline" size="sm" disabled={safePage === 0} onClick={() => setPage(safePage - 1)}>
            Previous
          </Button>
          <span className="text-muted-foreground">
            {safePage + 1} / {pageCount}
          </span>
          <Button
            variant="outline"
            size="sm"
            disabled={safePage + 1 >= pageCount}
            onClick={() => setPage(safePage + 1)}
          >
            Next
          </Button>
        </nav>}
      </div>}
    </div>
  );
}
