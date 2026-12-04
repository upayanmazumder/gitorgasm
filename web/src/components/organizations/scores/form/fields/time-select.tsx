'use client';

import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  ToggleGroup,
  ToggleGroupItem,
} from '@/components/ui';
import type { LocalTime } from '@/utils/time';

const HOURS = Array.from({ length: 12 }, (_, index) => String(index + 1));
const pad = (minute: number) => String(minute).padStart(2, '0');

function minutes(current: number): string[] {
  const steps = Array.from({ length: 12 }, (_, index) => index * 5);
  if (!steps.includes(current)) steps.push(current);
  return steps.sort((a, b) => a - b).map(pad);
}

interface Props {
  label: string;
  value: LocalTime;
  onChange: (value: LocalTime) => void;
}

export function TimeSelect({ label, value, onChange }: Props) {
  return (
    <fieldset className="flex items-center gap-2">
      <legend className="sr-only">{label}</legend>
      <span aria-hidden="true" className="w-20 text-sm text-muted-foreground">
        {label}
      </span>
      <Choice
        label={`${label} hour`}
        options={HOURS}
        value={String(value.hour12)}
        onChange={hour => onChange({ ...value, hour12: Number(hour) })}
      />
      <Choice
        label={`${label} minute`}
        options={minutes(value.minute)}
        value={pad(value.minute)}
        onChange={minute => onChange({ ...value, minute: Number(minute) })}
      />
      <ToggleGroup
        aria-label={`${label} AM or PM`}
        variant="outline"
        size="sm"
        spacing={0}
        value={[value.meridiem]}
        onValueChange={next => {
          const meridiem = next[0];
          if (meridiem === 'AM' || meridiem === 'PM') onChange({ ...value, meridiem });
        }}
      >
        <ToggleGroupItem value="AM">AM</ToggleGroupItem>
        <ToggleGroupItem value="PM">PM</ToggleGroupItem>
      </ToggleGroup>
    </fieldset>
  );
}

interface ChoiceProps {
  label: string;
  options: string[];
  value: string;
  onChange: (value: string) => void;
}

function Choice({ label, options, value, onChange }: ChoiceProps) {
  return (
    <Select value={value} onValueChange={next => next && onChange(next)}>
      <SelectTrigger aria-label={label} size="sm" className="w-18">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {options.map(option => (
          <SelectItem key={option} value={option}>
            {option}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
