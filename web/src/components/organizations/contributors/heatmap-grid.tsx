import { cn } from '@/lib/utils';

import type { Heatmap } from './data';
import { firstWeekday, intensity, monthLabels } from './heatmap-layout';

interface Props {
  days: Heatmap['days'];
  maximum: number;
  selected: number;
  onSelect(index: number): void;
}

const COLUMNS = 'auto-cols-[0.75rem] md:auto-cols-[0.875rem]';

export function HeatmapGrid({ days, maximum, selected, onSelect }: Props) {
  return (
    <div
      className="max-w-full overflow-x-auto"
      role="region"
      aria-label="Activity heatmap. Use Pick a day to read dates and counts."
      // A scrollable region must be focusable so keyboard users can scroll it.
      // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
      tabIndex={0}
    >
      <div aria-hidden="true" className="w-max space-y-1 p-1">
        <div className={cn('grid grid-flow-col gap-1 text-xs text-muted-foreground', COLUMNS)}>
          {monthLabels(days).map(({ column, label }) => (
            <span
              key={column}
              className="overflow-visible whitespace-nowrap"
              style={{ gridColumnStart: column + 1 }}
            >
              {label}
            </span>
          ))}
        </div>
        <ol className={cn('grid grid-flow-col grid-rows-7 gap-1', COLUMNS)}>
          {days.map((bucket, index) => (
            <li
              key={bucket.date}
              onPointerEnter={() => onSelect(index)}
              className={cn(
                'size-3 rounded-sm md:size-3.5',
                intensity(bucket.count, maximum),
                selected === index && 'ring-2 ring-foreground'
              )}
              style={index === 0 ? { gridRowStart: firstWeekday(bucket.date) + 1 } : undefined}
            />
          ))}
        </ol>
      </div>
    </div>
  );
}
