'use client';

import { Copy } from 'lucide-react';
import { toast } from 'sonner';

import { Button } from '@/components/ui/button';

interface Props {
  value: string;
  label: string;
}

export function CopyButton({ value, label }: Props) {
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      toast.success('Copied');
    } catch {
      toast.error('Could not copy. Select the text instead.');
    }
  };

  return (
    <Button type="button" variant="ghost" size="icon-sm" aria-label={label} onClick={copy}>
      <Copy aria-hidden="true" />
    </Button>
  );
}
