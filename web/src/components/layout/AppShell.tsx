import { useRef, type ReactNode } from 'react';
import { BookOpen, ChevronDown, CircleHelp, Menu } from 'lucide-react';

import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Separator } from '@/components/ui/separator';
import { TooltipProvider } from '@/components/ui/tooltip';
import { accessLabel, canOpenView, isScoped, type Can } from '@/lib/access.ts';
import type { ServiceView, SessionInfo } from '@/lib/api.ts';
import type { NotificationPreview } from '@/lib/use-notification-preview.ts';
import { navGroups, type ViewId } from '@/lib/views.ts';
import NotificationBell from './NotificationBell.tsx';
import ServiceSwitcher from './ServiceSwitcher.tsx';
import ThemeToggle from './ThemeToggle.tsx';
import UserMenu from './UserMenu.tsx';

export default function AppShell({
  view,
  onView,
  services,
  selectedId,
  onSelectService,
  onLogout,
  onUnauthorized,
  session,
  can,
  notificationPreview,
  children,
}: {
  view: ViewId;
  onView: (view: ViewId) => void;
  services: ServiceView[];
  selectedId: string | null;
  onSelectService: (id: string | null) => void;
  onLogout: () => void;
  onUnauthorized: () => void;
  session: SessionInfo;
  can: Can;
  notificationPreview?: NotificationPreview;
  children: ReactNode;
}) {
  const main = useRef<HTMLElement>(null);
  const focusMainAfterMenu = useRef(false);
  const focusMain = () => main.current?.focus();
  const markMenuNavigation = () => {
    focusMainAfterMenu.current = true;
  };

  const openViewFromMenu = (next: ViewId) => {
    markMenuNavigation();
    onView(next);
  };

  const onMenuCloseAutoFocus = (event: Event) => {
    if (!focusMainAfterMenu.current) return;
    focusMainAfterMenu.current = false;
    event.preventDefault();
    focusMain();
  };

  // Entries the user cannot open are hidden, not disabled: they are
  // never available to this account.
  const visibleGroups = navGroups
    .map((group) => ({
      ...group,
      items: group.items.filter((tab) => canOpenView(tab.id, session, can)),
    }))
    .filter((group) => group.items.length > 0);

  // Admins are the unmarked case; everyone else sees their real access.
  const limited = session.role !== 'admin' || isScoped(session);

  const activeGroup = (groupId: string): boolean =>
    visibleGroups.some((group) => group.id === groupId && group.items.some((tab) => tab.id === view));

  return (
    <TooltipProvider>
      <div className="bg-background min-h-screen">
        <a
          href="#main-content"
          className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-4 focus:z-50 focus:rounded-md focus:border focus:bg-background focus:px-3 focus:py-2 focus:text-foreground"
          onClick={(event) => {
            event.preventDefault();
            focusMain();
          }}
        >
          Skip to main content
        </a>
        <header className="border-border bg-card sticky top-0 z-40 border-b">
          <div className="mx-auto flex h-14 max-w-6xl items-center gap-2 px-4">
            <span className="text-sm font-semibold tracking-tight">touchgrass</span>
            {limited && (
              <Badge
                className="hidden sm:inline-flex"
                variant="secondary"
                title={
                  isScoped(session)
                    ? 'Your role, and the services an admin granted you'
                    : 'Your role across every service'
                }
              >
                {accessLabel(session)}
              </Badge>
            )}
            <Separator orientation="vertical" className="mx-1 hidden h-5 md:block" />

            <div className="hidden md:block">
              <ServiceSwitcher
                services={services}
                selectedId={selectedId}
                onSelect={(id) => {
                  markMenuNavigation();
                  onSelectService(id);
                }}
                onCloseAutoFocus={onMenuCloseAutoFocus}
              />
            </div>

            <nav aria-label="Primary" className="ml-2 hidden items-center gap-1 lg:flex">
              {visibleGroups.map((group) => (
                <DropdownMenu key={group.id}>
                  <DropdownMenuTrigger asChild>
                    <Button
                      variant={activeGroup(group.id) ? 'secondary' : 'ghost'}
                      size="sm"
                      aria-current={activeGroup(group.id) ? 'page' : undefined}
                    >
                      {group.label}
                      <ChevronDown className="h-3.5 w-3.5 opacity-50" aria-hidden />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="start" onCloseAutoFocus={onMenuCloseAutoFocus}>
                    {group.items.map((tab) => (
                      <DropdownMenuItem
                        key={tab.id}
                        aria-current={view === tab.id ? 'page' : undefined}
                        onSelect={() => openViewFromMenu(tab.id)}
                      >
                        {tab.label}
                      </DropdownMenuItem>
                    ))}
                  </DropdownMenuContent>
                </DropdownMenu>
              ))}
            </nav>

            <div className="ml-auto flex items-center gap-1">
              <Button
                variant={view === 'help' ? 'secondary' : 'ghost'}
                size="icon"
                aria-label="Help and how-to guides"
                title="Help and how-to guides"
                onClick={() => {
                  onView('help');
                  focusMain();
                }}
              >
                <CircleHelp className="h-4 w-4" aria-hidden />
              </Button>
              {notificationPreview !== undefined && (
                <NotificationBell
                  preview={notificationPreview}
                  onUnauthorized={onUnauthorized}
                  isAdmin={can('notifications.ack')}
                  onNavigate={markMenuNavigation}
                  onCloseAutoFocus={onMenuCloseAutoFocus}
                />
              )}
              <ThemeToggle />
              <UserMenu username={session.username} access={accessLabel(session)} onLogout={onLogout} />
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button variant="ghost" size="icon" aria-label="Menu" className="lg:hidden">
                    <Menu className="h-4 w-4" aria-hidden />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-48" onCloseAutoFocus={onMenuCloseAutoFocus}>
                  {visibleGroups.map((group, index) => (
                    <DropdownMenuGroup key={group.id}>
                      {index > 0 && <DropdownMenuSeparator />}
                      <DropdownMenuLabel>{group.label}</DropdownMenuLabel>
                      {group.items.map((tab) => (
                        <DropdownMenuItem
                          key={tab.id}
                          aria-current={view === tab.id ? 'page' : undefined}
                          onSelect={() => openViewFromMenu(tab.id)}
                        >
                          {tab.label}
                        </DropdownMenuItem>
                      ))}
                    </DropdownMenuGroup>
                  ))}
                  <DropdownMenuSeparator />
                  <DropdownMenuItem onSelect={() => openViewFromMenu('help')}>
                    <CircleHelp aria-hidden />
                    Help and how-to guides
                  </DropdownMenuItem>
                  <DropdownMenuItem asChild>
                    <a href="/docs/" target="_blank" rel="noreferrer">
                      <BookOpen aria-hidden />
                      Full documentation
                    </a>
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          </div>
        </header>

        <main id="main-content" tabIndex={-1} ref={main} className="mx-auto max-w-6xl scroll-mt-14 space-y-4 px-4 py-6">
          {children}
        </main>
      </div>
    </TooltipProvider>
  );
}
