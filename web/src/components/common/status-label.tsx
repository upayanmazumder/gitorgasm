import type { ReactNode } from 'react';

import { cn } from '@/lib/utils';

export type StatusTone = 'neutral' | 'info' | 'success' | 'warning' | 'error' | 'working';

const DOT: Record<StatusTone, string> = {
  neutral: 'bg-muted-foreground',
  info: 'bg-info',
  success: 'bg-success',
  warning: 'bg-warning',
  error: 'bg-destructive',
  working: 'bg-info motion-safe:animate-pulse',
};

interface Props {
  tone: StatusTone;
  children: ReactNode;
  className?: string;
}

export function StatusLabel({ tone, children, className }: Props) {
  return (
    <span className={cn('inline-flex items-center gap-1.5 text-sm', className)}>
      <span aria-hidden="true" className={cn('size-2 shrink-0 rounded-full', DOT[tone])} />
      {children}
    </span>
  );
}
