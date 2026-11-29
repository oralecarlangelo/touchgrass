import { Copy } from 'lucide-react';
import { toast } from 'sonner';

import { Button } from '@/components/ui/button';

export default function CopyButton({ value, label }: { value: string; label: string }) {
  async function copy(): Promise<void> {
    try {
      await navigator.clipboard.writeText(value);
      toast.success('Copied.');
    } catch {
      toast.error('Couldn’t copy. Select the text and copy it instead.');
    }
  }

  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      className="size-6 shrink-0"
      aria-label={label}
      title={label}
      onClick={() => void copy()}
    >
      <Copy className="size-3" aria-hidden />
    </Button>
  );
}
