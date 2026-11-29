import { useState } from 'react';
import { ArrowRight, Bell, CheckCheck, Inbox, LoaderCircle, Rocket, ShieldAlert } from 'lucide-react';
import { toast } from 'sonner';

import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { isUnauthorized, markNotificationsRead } from '@/lib/api.ts';
import { timeAgo } from '@/lib/format.ts';
import { alertHref } from '@/lib/investigation.ts';
import { notificationPresentation } from '@/lib/notification-presentation.ts';
import { notificationPreviewLimit, type NotificationPreview } from '@/lib/use-notification-preview.ts';

export default function NotificationBell({
  preview,
  onUnauthorized,
  isAdmin,
  onNavigate,
  onCloseAutoFocus,
}: {
  preview: NotificationPreview;
  onUnauthorized: () => void;
  isAdmin: boolean;
  onNavigate: () => void;
  onCloseAutoFocus: (event: Event) => void;
}) {
  const { data, error, loading, retry, onReadChange } = preview;
  const [marking, setMarking] = useState(false);
  const items = data?.notifications ?? [];
  const unread = data?.unread ?? 0;

  async function markAll() {
    setMarking(true);
    try {
      const { marked } = await markNotificationsRead('');
      onReadChange();
      toast.success(marked === 0 ? 'You’re all caught up.' : `Marked ${marked} ${marked === 1 ? 'notification' : 'notifications'} as read.`);
    } catch (err) {
      if (isUnauthorized(err)) {
        onUnauthorized();
        return;
      }
      toast.error('Couldn’t mark notifications as read. Try again.');
    } finally {
      setMarking(false);
    }
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" aria-label={data === null ? 'Notifications' : `Notifications, ${unread} unread`}>
          <span className="relative">
            <Bell className="h-4 w-4" aria-hidden />
            {unread > 0 && (
              <span
                aria-hidden
                className="bg-primary text-primary-foreground absolute -top-2 -right-2 flex h-4 min-w-4 items-center justify-center rounded-full px-1 text-[10px] font-semibold tabular-nums"
              >
                {unread > 9 ? '9+' : unread}
              </span>
            )}
          </span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-80 max-w-[calc(100vw-1rem)]" onCloseAutoFocus={onCloseAutoFocus}>
        <DropdownMenuLabel className="flex items-center justify-between gap-2 px-3 py-2.5">
          <span className="text-foreground text-sm font-semibold">Notifications</span>
          {data !== null && <span className="text-muted-foreground text-xs tabular-nums">{unread} unread</span>}
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        {items.length === 0 && (
          <div role="status" className="text-muted-foreground flex flex-col items-center gap-2 px-3 py-5 text-center text-sm">
            {loading ? <LoaderCircle aria-hidden className="size-5 animate-spin motion-reduce:animate-none" /> : <Inbox aria-hidden className="size-5" />}
            {error !== null ? 'Couldn’t load notifications.' : loading ? 'Loading notifications…' : 'No recent notifications.'}
          </div>
        )}
        {items.slice(0, notificationPreviewLimit).map((item) => {
          const { title, severity } = notificationPresentation(item);
          const Icon = item.kind === 'security' ? ShieldAlert : item.kind === 'deploy' ? Rocket : Bell;
          const isUnread = item.read_at === null;

          return (
            <DropdownMenuItem key={item.id} asChild className="items-start gap-2.5 px-3 py-2" onSelect={onNavigate}>
              <a href={alertHref(item.id)}>
                <span className={`flex size-8 shrink-0 items-center justify-center rounded-md ${severity === 'critical' ? 'bg-destructive/10 text-destructive' : 'bg-muted text-muted-foreground'}`}>
                  <Icon aria-hidden />
                </span>
                <span className="min-w-0 flex-1">
                  <span className={isUnread ? 'block truncate text-sm font-semibold' : 'block truncate text-sm font-medium'}>
                    {title}
                  </span>
                  <span className="text-muted-foreground block truncate text-xs">
                    {[item.service_id, timeAgo(item.created_at)].filter(Boolean).join(' · ')}
                  </span>
                  {severity === 'critical' && <span className="sr-only">Critical severity</span>}
                </span>
                {isUnread && (
                  <>
                    <span className="bg-primary mt-2 size-1.5 shrink-0 rounded-full" aria-hidden />
                    <span className="sr-only">Unread</span>
                  </>
                )}
              </a>
            </DropdownMenuItem>
          );
        })}
        <DropdownMenuSeparator />
        {error !== null && items.length === 0 && (
          <DropdownMenuItem className="px-3 py-2" onSelect={retry}>Retry loading</DropdownMenuItem>
        )}
        {(unread > 0 || marking) && isAdmin && (
          <DropdownMenuItem className="gap-2 px-3 py-2" disabled={marking} onSelect={() => void markAll()}>
            {marking ? <LoaderCircle aria-hidden className="animate-spin motion-reduce:animate-none" /> : <CheckCheck aria-hidden />}
            {marking ? 'Marking as read…' : 'Mark all as read'}
          </DropdownMenuItem>
        )}
        <DropdownMenuItem asChild className="justify-between px-3 py-2 text-sm font-medium" onSelect={onNavigate}>
          <a href="#/notifications">Open inbox <ArrowRight aria-hidden /></a>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
