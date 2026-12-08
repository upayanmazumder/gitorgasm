'use client';

import type { ReactNode } from 'react';
import { CircleAlert, CircleCheck, CircleDot, CircleX, Info, LoaderCircle } from 'lucide-react';

import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';

export type StatusTone = 'neutral' | 'info' | 'success' | 'warning' | 'error' | 'working';

const ICONS = {
  neutral: CircleDot,
  info: Info,
  success: CircleCheck,
  warning: CircleAlert,
  error: CircleX,
  working: LoaderCircle,
} as const;

const COLORS: Record<StatusTone, string> = {
  neutral: 'text-muted-foreground',
  info: 'text-info',
  success: 'text-success',
  warning: 'text-warning',
  error: 'text-destructive',
  working: 'text-info motion-safe:animate-spin',
};

interface Props {
  tone: StatusTone;
  children: ReactNode;
  className?: string;
  // Inside a button or link the parent takes focus, so the icon must not.
  focusable?: boolean;
}

// A colored icon. The label shows on hover or focus and is always read by screen readers.
export function StatusLabel({ tone, children, className, focusable = true }: Props) {
  const Icon = ICONS[tone];
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <span
            // Keyboard users need focus to open the label tooltip.
            // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
            tabIndex={focusable ? 0 : undefined}
            className={cn('inline-flex size-5 shrink-0 items-center justify-center', className)}
          />
        }
      >
        <Icon aria-hidden="true" className={cn('size-4', COLORS[tone])} />
        <span className="sr-only">{children}</span>
      </TooltipTrigger>
      <TooltipContent>{children}</TooltipContent>
    </Tooltip>
  );
}
