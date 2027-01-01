import { useMemo, useState } from 'react';
import {
  ArrowLeft, ArrowUpRight, Box, CircleCheck, CircleDot, ClipboardList,
  Eye, EyeOff, Info, ListChecks, ShieldAlert, TriangleAlert,
} from 'lucide-react';

import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import type { SecurityFinding } from '@/lib/api.ts';
import { securityRuleLabel } from '@/lib/notification-presentation.ts';
import { findingCollector, inventoryLabels, recommendedResponse, severityLabel } from '@/lib/security.ts';
import { formatTime } from '@/lib/format.ts';

const statusPresentation = {
  open: { label: 'Open', icon: CircleDot, color: 'text-blue-700 dark:text-blue-300' },
  acknowledged: { label: 'Acknowledged', icon: Eye, color: 'text-muted-foreground' },
  resolved: { label: 'Resolved', icon: CircleCheck, color: 'text-emerald-700 dark:text-emerald-300' },
  suppressed: { label: 'Suppressed', icon: EyeOff, color: 'text-muted-foreground' },
};

export default function FindingDetail({
  finding,
  isAdmin,
  busy,
  onClose,
  onContainer,
  onAcknowledge,
  onResolve,
  onSuppress,
}: {
  finding: SecurityFinding;
  isAdmin: boolean;
  busy: boolean;
  onClose: () => void;
  onContainer: (id: string) => void;
  onAcknowledge: () => void;
  onResolve: () => void;
  onSuppress: (reason: string, until: string | null) => void;
}) {
  const [reason, setReason] = useState('');
  const [expiryMode, setExpiryMode] = useState<'expires' | 'non-expiring'>('expires');
  const [until, setUntil] = useState('');
  const evidence = useMemo(() => Object.entries(finding.evidence).sort(([a], [b]) => a.localeCompare(b)), [finding.evidence]);
  const canSuppress = reason.trim() !== '' && (expiryMode === 'non-expiring' || until !== '');
  const collector = findingCollector(finding);
  const status = statusPresentation[finding.status];
  const StatusIcon = status.icon;
  const SeverityIcon = finding.severity === 'critical' ? ShieldAlert : finding.severity === 'high' ? TriangleAlert : Info;
  const severityColor = finding.severity === 'high'
    ? 'bg-amber-500/10 text-amber-800 dark:text-amber-300'
    : '';

  return (
    <section aria-label="Security finding detail" tabIndex={-1} className="space-y-5">
      <div className="flex flex-col items-start gap-3">
        <Button variant="ghost" size="sm" className="-ml-2.5" onClick={onClose}>
          <ArrowLeft aria-hidden />
          Back to findings
        </Button>
        <div className="min-w-0 space-y-2">
          <p className="text-muted-foreground text-sm font-medium">Finding #{finding.id} · Episode {finding.episode}</p>
          <h2 className="text-2xl font-semibold tracking-tight sm:text-3xl">{securityRuleLabel(finding.rule_id)}</h2>
          <p className="text-muted-foreground break-all font-mono text-xs">{finding.rule_id}</p>
          <div className="flex flex-wrap gap-2">
            <Badge variant={finding.severity === 'critical' ? 'destructive' : 'secondary'} className={severityColor}>
              <SeverityIcon aria-hidden />
              {severityLabel(finding.severity)} severity
            </Badge>
            <Badge variant="outline" className={status.color}>
              <StatusIcon aria-hidden />
              {status.label}
            </Badge>
          </div>
        </div>
      </div>

      <div className="grid gap-4 lg:grid-cols-2">
        <Card className="min-w-0">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base font-semibold">
              <ListChecks className="text-muted-foreground size-4" aria-hidden />
              What to check
            </CardTitle>
            <CardDescription className="leading-relaxed">{recommendedResponse(finding)}</CardDescription>
          </CardHeader>
          <CardContent className="space-y-3 text-sm">
            {finding.inventory_match === 'unmatched' && (
              <p>Check the original container ID against deployment history. A replacement can reuse its name while the earlier finding stays open.</p>
            )}
            {finding.inventory_match === 'external' ? <p>{finding.container_id}</p> : collector === null ? (
              <Button
                variant="outline"
                className="h-auto max-w-full justify-start whitespace-normal py-1.5 text-left"
                onClick={() => onContainer(finding.container_id)}
              >
                <Box aria-hidden />
                <span className="break-all">Container <code className="text-xs">{finding.container_id}</code></span>
                <ArrowUpRight className="size-3" aria-hidden />
              </Button>
            ) : <p className="font-medium">{collector}</p>}
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2">
              {finding.inventory_match && <><dt className="text-muted-foreground">Inventory</dt><dd>{inventoryLabels[finding.inventory_match]}</dd></>}
              <dt className="text-muted-foreground">In-app alert</dt>
              <dd>{finding.notification_status === 'delivered' ? 'Recorded' : finding.notification_status === 'degraded' ? 'Failed to record' : 'No record'}</dd>
              <dt className="text-muted-foreground">Category</dt><dd className="capitalize">{finding.category}</dd>
              <dt className="text-muted-foreground">Confidence</dt><dd className="capitalize">{finding.confidence}</dd>
              <dt className="text-muted-foreground">First seen</dt><dd>{formatTime(finding.opened_at)}</dd>
              <dt className="text-muted-foreground">Last seen</dt><dd>{formatTime(finding.last_seen_at)}</dd>
              <dt className="text-muted-foreground">Occurrences</dt><dd className="font-medium tabular-nums">{finding.occurrence_count.toLocaleString()}</dd>
              <dt className="text-muted-foreground">Fingerprint</dt><dd className="break-all font-mono text-xs">{finding.fingerprint}</dd>
            </dl>
          </CardContent>
        </Card>

        <Card className="min-w-0">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base font-semibold">
              <ClipboardList className="text-muted-foreground size-4" aria-hidden />
              Recorded evidence
            </CardTitle>
          </CardHeader>
          <CardContent>
            {evidence.length === 0 ? (
              <p className="text-muted-foreground text-sm">No evidence details are available for this finding.</p>
            ) : (
              <dl className="space-y-2">
                {evidence.map(([key, value]) => (
                  <div key={key} className="bg-muted/30 rounded-md border px-3 py-2">
                    <dt className="text-muted-foreground text-xs font-medium first-letter:uppercase">{key.replace(/_/g, ' ')}</dt>
                    <dd className="mt-0.5 break-all font-mono text-sm">{value || 'Unavailable'}</dd>
                  </div>
                ))}
              </dl>
            )}
          </CardContent>
        </Card>
      </div>

      {isAdmin ? (
        <Card>
          <CardHeader>
            <CardTitle className="text-base font-semibold">Finding actions</CardTitle>
            <CardDescription>These actions only update the finding and record your username in the audit log.</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" disabled={busy || finding.status !== 'open'} onClick={onAcknowledge}>Acknowledge</Button>
              <Button disabled={busy || finding.status === 'resolved'} onClick={onResolve}>Resolve</Button>
            </div>
            <div className="grid gap-3 md:grid-cols-3">
              <div className="space-y-1.5 md:col-span-3">
                <Label htmlFor="suppression-reason">Suppression reason</Label>
                <Input id="suppression-reason" value={reason} onChange={(event) => setReason(event.target.value)} placeholder="Explain why this finding can be suppressed" />
              </div>
              <div className="space-y-1.5">
                <Label>Duration</Label>
                <Select value={expiryMode} onValueChange={(value) => setExpiryMode(value as typeof expiryMode)}>
                  <SelectTrigger aria-label="Suppression duration"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem value="expires">Expires</SelectItem>
                    <SelectItem value="non-expiring">Non-expiring</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              {expiryMode === 'expires' && (
                <div className="space-y-1.5">
                  <Label htmlFor="suppression-until">Expires at</Label>
                  <Input id="suppression-until" type="datetime-local" value={until} onChange={(event) => setUntil(event.target.value)} />
                </div>
              )}
              <div className="flex items-end">
                <Button variant="secondary" disabled={busy || !canSuppress || finding.status === 'resolved'} onClick={() => onSuppress(reason.trim(), expiryMode === 'non-expiring' ? null : new Date(until).toISOString())}>Suppress</Button>
              </div>
            </div>
          </CardContent>
        </Card>
      ) : (
        <p className="text-muted-foreground text-sm">Read-only access. An admin can acknowledge, resolve, or suppress this finding.</p>
      )}
    </section>
  );
}
