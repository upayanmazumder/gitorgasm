'use client';

import { ChartBar, ChartPie, Table2 } from 'lucide-react';

import { ToggleGroup, ToggleGroupItem } from '@/components/ui';

import type { BreakdownView } from './breakdown-model';

const OPTIONS = [
  { value: 'donut', label: 'Chart', Icon: ChartPie },
  { value: 'bars', label: 'Bars', Icon: ChartBar },
  { value: 'table', label: 'Table', Icon: Table2 },
] as const;

interface Props {
  value: BreakdownView;
  onChange: (value: BreakdownView) => void;
}

export function BreakdownSwitch({ value, onChange }: Props) {
  return (
    <ToggleGroup
      aria-label="Breakdown view"
      variant="outline"
      size="sm"
      value={[value]}
      onValueChange={next => {
        const picked = OPTIONS.find(option => option.value === next[0]);
        if (picked) onChange(picked.value);
      }}
    >
      {OPTIONS.map(({ value: option, label, Icon }) => (
        <ToggleGroupItem key={option} value={option}>
          <Icon aria-hidden="true" />
          {label}
        </ToggleGroupItem>
      ))}
    </ToggleGroup>
  );
}
