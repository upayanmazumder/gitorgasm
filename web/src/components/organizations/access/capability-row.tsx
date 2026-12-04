import { CircleCheck, CircleX, LoaderCircle } from 'lucide-react';

import { cn } from '@/lib/utils';

interface Props {
  label: string;
  // null while the answer is still being checked.
  available: boolean | null;
  status: string;
  reason?: string;
}

function StatusIcon({ available }: { available: boolean | null }) {
  if (available === null) {
    return (
      <LoaderCircle
        aria-hidden="true"
        className="mt-0.5 size-4 shrink-0 text-muted-foreground motion-safe:animate-spin"
      />
    );
  }
  const Icon = available ? CircleCheck : CircleX;
  return (
    <Icon
      aria-hidden="true"
      className={cn('mt-0.5 size-4 shrink-0', available ? 'text-success' : 'text-muted-foreground')}
    />
  );
}

export function CapabilityRow({ label, available, status, reason }: Props) {
  return (
    <li className="flex gap-3">
      <StatusIcon available={available} />
      <div className="min-w-0 space-y-0.5">
        <p className="font-medium">{label}</p>
        <p className="text-sm">{status}</p>
        {reason && <p className="text-sm text-muted-foreground">{reason}</p>}
      </div>
    </li>
  );
}
