'use client';

import { useId, useState } from 'react';
import { CalendarDays } from 'lucide-react';

import {
  Button,
  Calendar,
  Field,
  FieldLabel,
  FieldTitle,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Switch,
} from '@/components/ui';
import { useIsMobile } from '@/hooks';
import { formatDate, formatInstantRange, localZoneLabel, parseInstant } from '@/utils/time';

import { hasTimes, toInstants, toRangeValue } from './date-range';
import { TimeSelect } from './time-select';
import type { RangeValue } from './types';

interface Props {
  start: string;
  end: string;
  onChange: (start: string, end: string) => void;
}

function summary(start: string, end: string): string {
  const from = parseInstant(start);
  const to = parseInstant(end);
  if (from && to) return formatInstantRange(from, to);
  return from ? `${formatDate(from)} – pick an end date` : 'Pick dates';
}

export function DateRangeField({ start, end, onChange }: Props) {
  const titleId = useId();
  const triggerId = useId();
  const switchId = useId();
  const mobile = useIsMobile();
  const [manual, setManual] = useState(false);
  const timed = manual || hasTimes(start, end);
  const value = toRangeValue(start, end, timed);

  const emit = (next: RangeValue, withTimes = timed) => onChange(...toInstants(next, withTimes));
  // The picked days stay put; only how their bounds become instants changes.
  const toggleTimes = (on: boolean) => {
    setManual(on);
    emit(value, on);
  };

  return (
    <Field className="w-auto">
      <FieldTitle id={titleId}>Dates</FieldTitle>
      <Popover>
        <PopoverTrigger
          render={
            <Button id={triggerId} variant="outline" aria-labelledby={`${titleId} ${triggerId}`} />
          }
        >
          <CalendarDays aria-hidden="true" />
          {summary(start, end)}
        </PopoverTrigger>
        <PopoverContent align="start" className="w-auto space-y-4">
          <Calendar
            mode="range"
            numberOfMonths={mobile ? 1 : 2}
            defaultMonth={value.range?.from}
            selected={value.range}
            onSelect={range => emit({ ...value, range })}
          />
          <Field orientation="horizontal">
            <Switch id={switchId} checked={timed} onCheckedChange={toggleTimes} />
            <FieldLabel htmlFor={switchId}>Set times</FieldLabel>
          </Field>
          {timed && (
            <div className="space-y-2">
              <TimeSelect
                label="Start time"
                value={value.startTime}
                onChange={startTime => emit({ ...value, startTime })}
              />
              <TimeSelect
                label="End time"
                value={value.endTime}
                onChange={endTime => emit({ ...value, endTime })}
              />
            </div>
          )}
          <p className="text-sm text-muted-foreground">
            Times are in your time zone ({localZoneLabel()}).
          </p>
        </PopoverContent>
      </Popover>
    </Field>
  );
}
