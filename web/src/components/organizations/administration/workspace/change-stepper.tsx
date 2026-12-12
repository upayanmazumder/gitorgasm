import { Check } from 'lucide-react';

import { cn } from '@/lib/utils';

import { CHANGE_STEPS, STEP_LABELS } from './change-steps';
import type { ChangeStep } from './types';

export function ChangeStepper({ current }: { current: ChangeStep }) {
  const position = CHANGE_STEPS.indexOf(current);
  return (
    <ol aria-label="Steps" className="flex flex-wrap items-center gap-x-4 gap-y-2">
      {CHANGE_STEPS.map((step, index) => {
        const done = index < position;
        const active = index === position;
        return (
          <li
            key={step}
            aria-current={active ? 'step' : undefined}
            className={cn(
              'flex items-center gap-2 text-sm',
              active ? 'font-semibold text-foreground' : 'text-muted-foreground'
            )}
          >
            <span
              aria-hidden="true"
              className={cn(
                'flex size-6 items-center justify-center rounded-full border text-xs font-semibold tabular',
                active &&
                  'border-sidebar-primary bg-sidebar-primary text-sidebar-primary-foreground',
                done && 'border-chart-1 bg-chart-1 text-primary-foreground',
                !active && !done && 'border-border'
              )}
            >
              {done ? <Check className="size-3.5" /> : index + 1}
            </span>
            {STEP_LABELS[step]}
            {done && <span className="sr-only"> (done)</span>}
          </li>
        );
      })}
    </ol>
  );
}
