import { lazy, Suspense, useEffect, useState } from 'react';

import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import ActivityTab from './ActivityTab.tsx';
import AlertsTab from './AlertsTab.tsx';
import IssuesTab from './IssuesTab.tsx';
import { envAccessFor, recordsAsSelf, type Can } from '@/lib/access.ts';
import type { ServiceView, SessionInfo } from '@/lib/api.ts';

const DeploysTab = lazy(() => import('./DeploysTab.tsx'));
const OverviewTab = lazy(() => import('./OverviewTab.tsx'));
const HistoryScreen = lazy(() => import('../HistoryScreen.tsx'));
const LogSearch = lazy(() => import('../logs/LogSearch.tsx'));
const EnvironmentTab = lazy(() => import('./EnvironmentTab.tsx'));
const PerformanceTab = lazy(() => import('./PerformanceTab.tsx'));

export type ServiceTab =
  | 'overview'
  | 'deploys'
  | 'environment'
  | 'performance'
  | 'logs'
  | 'activity'
  | 'issues'
  | 'alerts'
  | 'audit';

export default function ServiceWorkspace({
  service,
  serviceStatusStale = false,
  onBack,
  onServiceChanged,
  onUnauthorized,
  can,
  session,
  initialTab = 'overview',
  onTabChange,
}: {
  service: ServiceView;
  serviceStatusStale?: boolean;
  onBack: () => void;
  onServiceChanged: () => void;
  onUnauthorized: () => void;
  can: Can;
  session: SessionInfo;
  initialTab?: ServiceTab;
  onTabChange?: (tab: ServiceTab) => void;
}) {
  const [tab, setTab] = useState<ServiceTab>(initialTab);

  useEffect(() => {
    setTab(initialTab);
  }, [initialTab, service.id]);

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <Button variant="ghost" size="sm" onClick={onBack} aria-label="Back to services">
          ← Services
        </Button>
        <h1 className="text-lg font-semibold tracking-tight">{service.name}</h1>
        <Badge
          variant={
            serviceStatusStale || service.health === 'unknown'
              ? 'secondary'
              : service.health === 'healthy' ? 'default' : 'destructive'
          }
        >
          HTTP probe: {serviceStatusStale ? `stale (${service.health})` : service.health}
        </Badge>
        <span className="text-muted-foreground text-sm">
          {service.strategy}
          {service.live_color !== '' && ` · live ${service.live_color}`}
        </span>
      </div>

      <Tabs value={tab} onValueChange={(value) => {
          setTab(value as ServiceTab);
          onTabChange?.(value as ServiceTab);
        }}>
        {/* Nine tabs outgrow a phone-width viewport; let the strip scroll instead of the page. */}
        <div className="-mx-4 overflow-x-auto px-4 sm:mx-0 sm:px-0">
          <TabsList>
          <TabsTrigger value="overview">Overview</TabsTrigger>
          <TabsTrigger value="deploys">Deploys</TabsTrigger>
          <TabsTrigger value="environment">Environment</TabsTrigger>
          <TabsTrigger value="performance">Performance</TabsTrigger>
          <TabsTrigger value="logs">Logs</TabsTrigger>
          <TabsTrigger value="activity">Activity</TabsTrigger>
          <TabsTrigger value="issues">Issues</TabsTrigger>
          <TabsTrigger value="alerts">Alerts</TabsTrigger>
          <TabsTrigger value="audit">Audit</TabsTrigger>
          </TabsList>
        </div>

        <Suspense fallback={<p className="text-muted-foreground py-6 text-sm" role="status">Loading tab…</p>}>
          <TabsContent value="overview">
            {tab === 'overview' && (
              <OverviewTab service={service} statusStale={serviceStatusStale} onUnauthorized={onUnauthorized} />
            )}
          </TabsContent>
          <TabsContent value="deploys">
            {tab === 'deploys' && (
              <DeploysTab
                service={service}
                onServiceChanged={onServiceChanged}
                onUnauthorized={onUnauthorized}
                canTrigger={can('deploy.trigger', service.id)}
                canRecord={can('deploy.record', service.id)}
                recordAs={recordsAsSelf(session) ? session.username : null}
              />
            )}
          </TabsContent>
          <TabsContent value="environment">
            {tab === 'environment' && (
              <EnvironmentTab
                service={service}
                access={envAccessFor(can, service.id, session.username)}
                onUnauthorized={onUnauthorized}
              />
            )}
          </TabsContent>
          <TabsContent value="performance">
            {tab === 'performance' && (
              <PerformanceTab serviceId={service.id} onUnauthorized={onUnauthorized} />
            )}
          </TabsContent>
          <TabsContent value="logs">
            {tab === 'logs' && <LogSearch serviceId={service.id} onUnauthorized={onUnauthorized} />}
          </TabsContent>
          <TabsContent value="activity">
            {tab === 'activity' && (
              <ActivityTab serviceId={service.id} onUnauthorized={onUnauthorized} />
            )}
          </TabsContent>
          <TabsContent value="issues">
            {tab === 'issues' && (
              <IssuesTab serviceId={service.id} onUnauthorized={onUnauthorized} />
            )}
          </TabsContent>
          <TabsContent value="alerts">
            {tab === 'alerts' && (
              <AlertsTab
                serviceId={service.id}
                onUnauthorized={onUnauthorized}
                isAdmin={can('alerts.manage', service.id)}
              />
            )}
          </TabsContent>
          <TabsContent value="audit">
            {tab === 'audit' && (
              <HistoryScreen
                services={[service]}
                fixedServiceId={service.id}
                onUnauthorized={onUnauthorized}
              />
            )}
          </TabsContent>
        </Suspense>
      </Tabs>
    </div>
  );
}
