'use client';

import { useState } from 'react';

import { Field, Input, panelVariants } from '@/components/ui';
import { cn } from '@/lib';

import { DataStatus, PeriodLabel } from '../analytics/display';
import type { Heatmap } from './data';

interface Props {
  heatmap: Heatmap;
}

function intensity(count: number, maximum: number): string {
  if (!count) return 'bg-chart-track';
  if (count <= maximum / 3) return 'bg-chart-3';
  if (count <= (maximum * 2) / 3) return 'bg-chart-2';
  return 'bg-chart-1';
}

export function ActivityHeatmap({ heatmap }: Props) {
  const [selected, setSelected] = useState(364);
  const maximum = Math.max(0, ...heatmap.days.map(day => day.count));
  const day = heatmap.days[selected];
  const label = day
    ? `${day.date} (UTC): ${day.count} recorded ${day.count === 1 ? 'event' : 'events'}`
    : '';

  return (
    <section
      aria-labelledby="heatmap-heading"
      className={panelVariants({ className: 'min-w-0 space-y-4' })}
    >
      <h2 id="heatmap-heading">Daily activity</h2>
      <DataStatus state={heatmap.state} />
      <p className="text-sm text-muted-foreground">
        {heatmap.days.length
          ? '365 server-provided daily buckets. Each day is measured in UTC.'
          : 'Daily activity will appear after ingestion completes.'}
      </p>
      <PeriodLabel from={heatmap.from} to={heatmap.to} />
      {!!heatmap.days.length && (
        <>
          <div
            className="max-w-full overflow-x-auto"
            role="region"
            aria-label="365-day contribution heatmap, scroll horizontally for all days"
            tabIndex={0}
          >
            <ol
              aria-label="Daily recorded events, in date order"
              className="grid w-max auto-cols-[0.875rem] grid-flow-col grid-rows-7 gap-1 p-1"
            >
              {heatmap.days.map((bucket, index) => (
                <li
                  key={bucket.date}
                  className={cn(
                    'size-3.5 border border-transparent',
                    intensity(bucket.count, maximum),
                    selected === index && 'border-2 border-foreground'
                  )}
                  style={
                    index === 0
                      ? { gridRowStart: new Date(`${bucket.date}T00:00:00Z`).getUTCDay() + 1 }
                      : undefined
                  }
                >
                  <span
                    role="img"
                    aria-label={`${bucket.date} (UTC): ${bucket.count} recorded events`}
                    title={`${bucket.date} (UTC): ${bucket.count} recorded events`}
                    className="block h-full w-full"
                  />
                </li>
              ))}
            </ol>
          </div>
          <Field label="Explore a day (UTC)">
            <Input
              className="accent-foreground"
              type="range"
              min={0}
              max={heatmap.days.length - 1}
              step={1}
              value={selected}
              onChange={event => setSelected(Number(event.target.value))}
              aria-valuetext={label}
              aria-describedby="selected-activity-day"
            />
          </Field>
          <p id="selected-activity-day" className="tabular-nums">
            {label}
          </p>
          <p className="text-sm text-muted-foreground">
            Color intensity is relative to the busiest day ({maximum} events). Use the day control
            to read exact dates and counts; zero-activity days come from the server.
          </p>
          {!maximum && (
            <p className="text-muted-foreground">No recorded events in these 365 days.</p>
          )}
        </>
      )}
    </section>
  );
}
