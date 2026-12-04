import type { ReactNode } from 'react';
import { CircleCheck, CircleX, Info, TriangleAlert } from 'lucide-react';

import { Alert, AlertAction, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { cn } from '@/lib/utils';

type Tone = 'info' | 'success' | 'warning' | 'error';

const ICONS = { info: Info, success: CircleCheck, warning: TriangleAlert, error: CircleX };

const TONES: Record<Tone, string> = {
  info: 'border-info/40 *:[svg]:text-info',
  success: 'border-success/40 *:[svg]:text-success',
  warning: 'border-warning/40 *:[svg]:text-warning',
  error: 'border-destructive/50 *:[svg]:text-destructive',
};

interface Props {
  tone?: Tone;
  title?: string;
  children?: ReactNode;
  action?: ReactNode;
  live?: 'polite' | 'assertive' | 'off';
  className?: string;
}

export function Notice({ tone = 'info', title, children, action, live, className }: Props) {
  const Icon = ICONS[tone];
  const mode = live ?? (tone === 'error' ? 'assertive' : 'polite');
  const role = mode === 'assertive' ? 'alert' : mode === 'polite' ? 'status' : undefined;

  return (
    <Alert role={role} className={cn(TONES[tone], className)}>
      <Icon aria-hidden="true" />
      {title && <AlertTitle>{title}</AlertTitle>}
      {children && <AlertDescription className="text-foreground">{children}</AlertDescription>}
      {action && <AlertAction>{action}</AlertAction>}
    </Alert>
  );
}
