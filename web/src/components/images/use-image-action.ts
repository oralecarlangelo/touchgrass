import { useState } from 'react';

import { isUnauthorized } from '@/lib/api.ts';

// useImageAction runs one dialog's change and keeps the server's message
// in the dialog when it is refused.
export function useImageAction(onUnauthorized: () => void) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function run(action: () => Promise<void>): Promise<boolean> {
    setBusy(true);
    setError(null);
    try {
      await action();
      return true;
    } catch (err) {
      if (isUnauthorized(err)) {
        onUnauthorized();
        return false;
      }
      setError(err instanceof Error ? err.message : String(err));
      return false;
    } finally {
      setBusy(false);
    }
  }

  return { busy, error, setError, run };
}

export interface ImageDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  // onDone receives the confirmation to show once the change succeeded.
  onDone: (message: string) => void;
  onUnauthorized: () => void;
  // returnFocus is where keyboard focus goes when the dialog closes.
  returnFocus?: () => void;
}

export function closeAutoFocus(returnFocus: (() => void) | undefined) {
  return (event: Event) => {
    if (returnFocus === undefined) return;
    event.preventDefault();
    returnFocus();
  };
}

export function imageLabel(tags: string[], id: string): string {
  return tags[0] ?? `unnamed image ${id.replace(/^sha256:/, '').slice(0, 12)}`;
}
