import type { ReactNode } from 'react';

import { Badge } from '@/components/ui/badge';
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

const BORDER: Record<StatusTone, string> = {
  neutral: 'border-border',
  info: 'border-info/40',
  success: 'border-success/40',
  warning: 'border-warning/40',
  error: 'border-destructive/50',
  working: 'border-info/40',
};

interface Props {
  tone: StatusTone;
  children: ReactNode;
  className?: string;
}

export function StatusBadge({ tone, children, className }: Props) {
  return (
    <Badge variant="outline" className={cn('h-6 gap-1.5 text-sm', BORDER[tone], className)}>
      <span aria-hidden="true" className={cn('size-2 rounded-full', DOT[tone])} />
      {children}
    </Badge>
  );
}
