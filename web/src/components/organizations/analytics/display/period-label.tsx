'use client';

import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui';
import { useNow } from '@/hooks/use-now';
import { formatExact, formatInstantRange, parseInstant } from '@/utils/time';

interface Props {
  from: string | null;
  to: string | null;
}

export function PeriodLabel({ from, to }: Props) {
  const now = useNow();
  const start = parseInstant(from);
  const end = parseInstant(to);
  if (!start || !end) return null;

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <span
            // Keyboard users need focus to open the tooltip.
            // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
            tabIndex={0}
            className="cursor-help tabular underline decoration-muted-foreground/60 decoration-dotted underline-offset-4"
          />
        }
      >
        {/* The viewer's zone is unknown on the server, so text waits for the client. */}
        {now ? formatInstantRange(start, end, now) : ''}
      </TooltipTrigger>
      <TooltipContent>
        {now && (
          <>
            <span className="block">{formatExact(start)}</span>
            <span className="block">Ends just before {formatExact(end)}</span>
          </>
        )}
      </TooltipContent>
    </Tooltip>
  );
}
