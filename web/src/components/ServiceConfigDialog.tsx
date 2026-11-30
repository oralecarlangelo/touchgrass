import { useEffect, useMemo, useState } from 'react';
import { toast } from 'sonner';

import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { fetchServiceConfig, updateServiceConfig } from '@/lib/api.ts';
import { envDocsHref } from '@/lib/env.ts';
import {
  envFormOf,
  envFormProblems,
  formatConfig,
  parseConfigText,
  withEnvField,
  type EnvTextField,
} from '@/lib/serviceConfig.ts';

const envFields: { field: EnvTextField; label: string; placeholder: string; hint?: string }[] = [
  { field: 'path', label: 'Target path', placeholder: '/srv/app/.env', hint: 'Absolute path of the env file on this host.' },
  { field: 'owner', label: 'Owner', placeholder: 'app:app' },
  { field: 'mode', label: 'Mode', placeholder: '0600' },
  { field: 'validate_cmd', label: 'Validate command', placeholder: 'optional', hint: 'Runs before the file is written.' },
  {
    field: 'restart_cmd',
    label: 'Restart command',
    placeholder: 'optional',
    hint: 'Leave empty when a separate deploy picks the file up.',
  },
  { field: 'probe_url', label: 'Probe URL', placeholder: 'optional, http://127.0.0.1:8080/health' },
  { field: 'read_cmd', label: 'Read command', placeholder: 'optional adapter' },
  { field: 'write_cmd', label: 'Write command', placeholder: 'optional adapter' },
];

// ServiceConfigDialog edits a service's stored config: the env block
// through form fields, everything else as validated JSON. Admin only; the
// server re-validates and audits every save.
export default function ServiceConfigDialog({
  serviceId,
  onClose,
  onSaved,
}: {
  serviceId: string | null;
  onClose: () => void;
  onSaved?: (id: string) => void;
}) {
  const [text, setText] = useState('');
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (serviceId === null) {
      return;
    }

    const controller = new AbortController();
    setLoading(true);
    setError(null);
    setText('');

    fetchServiceConfig(serviceId, controller.signal)
      .then((view) => setText(formatConfig(view.config)))
      .catch((err: unknown) => {
        if (!controller.signal.aborted) {
          setError(err instanceof Error ? err.message : String(err));
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setLoading(false);
        }
      });

    return () => controller.abort();
  }, [serviceId]);

  const parsed = useMemo(() => parseConfigText(text), [text]);
  const form = 'config' in parsed ? envFormOf(parsed.config) : null;
  const problems = form !== null ? envFormProblems(form) : [];
  const jsonError = 'error' in parsed && text !== '' ? parsed.error : null;
  const canSave = !loading && !saving && 'config' in parsed && problems.length === 0;

  function setEnv(field: EnvTextField | 'sudo', value: string | boolean) {
    if ('config' in parsed) {
      setText(formatConfig(withEnvField(parsed.config, field, value)));
    }
  }

  async function handleSave() {
    if (serviceId === null || !('config' in parsed)) {
      return;
    }

    setSaving(true);
    setError(null);

    try {
      const saved = await updateServiceConfig(serviceId, parsed.config);
      setText(formatConfig(saved.config));
      toast.success(`Saved config for ${serviceId}`);
      onSaved?.(serviceId);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog
      open={serviceId !== null}
      onOpenChange={(open) => {
        if (!open && !saving) {
          onClose();
        }
      }}
    >
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Edit config · {serviceId}</DialogTitle>
          <DialogDescription>
            Saved configs are validated (required fields, executable scripts, env target) and recorded in the audit
            log. Config never holds env values; those stay encrypted in the Environment tab.{' '}
            <a href={envDocsHref} target="_blank" rel="noreferrer" className="text-primary underline-offset-4 hover:underline">
              Environment guide
            </a>
          </DialogDescription>
        </DialogHeader>

        {loading ? (
          <p className="text-muted-foreground text-sm">Loading config…</p>
        ) : (
          <div className="space-y-4">
            <fieldset className="space-y-3" disabled={form === null || saving} aria-label="Environment target">
              <legend className="text-sm font-medium">Environment target</legend>
              <div className="grid gap-3 sm:grid-cols-2">
                {envFields.map(({ field, label, placeholder, hint }) => (
                  <div key={field} className={field === 'path' ? 'space-y-1 sm:col-span-2' : 'space-y-1'}>
                    <Label htmlFor={`env-${field}`}>{label}</Label>
                    <Input
                      id={`env-${field}`}
                      value={form?.[field] ?? ''}
                      placeholder={placeholder}
                      className="font-mono text-xs"
                      onChange={(event) => setEnv(field, event.target.value)}
                    />
                    {hint !== undefined && <p className="text-muted-foreground text-xs">{hint}</p>}
                  </div>
                ))}
              </div>
              <div className="flex items-center gap-2">
                <Checkbox
                  id="env-sudo"
                  checked={form?.sudo ?? false}
                  onCheckedChange={(checked) => setEnv('sudo', checked === true)}
                />
                <Label htmlFor="env-sudo">Use sudo -n for file reads, writes and commands</Label>
              </div>
            </fieldset>

            <div className="space-y-1">
              <Label htmlFor="service-config-json">Full config (JSON)</Label>
              <textarea
                id="service-config-json"
                value={text}
                spellCheck={false}
                disabled={saving}
                onChange={(event) => setText(event.target.value)}
                className="border-input bg-background focus-visible:ring-ring/50 h-64 w-full rounded-md border p-3 font-mono text-xs focus-visible:ring-[3px] focus-visible:outline-none"
              />
            </div>

            {[jsonError, ...problems].filter((problem) => problem !== null).map((problem) => (
              <p key={problem} role="alert" className="text-destructive text-sm">
                {problem}
              </p>
            ))}
          </div>
        )}

        {error !== null && (
          <p role="alert" className="text-destructive text-sm">
            {error}
          </p>
        )}

        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={saving}>
            Cancel
          </Button>
          <Button onClick={() => void handleSave()} disabled={!canSave}>
            {saving ? 'Saving…' : 'Save config'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
