'use client';

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui';

import { PER_PAGE_OPTIONS } from './constants';
import type { PerPage } from './types';

interface Props {
  value: number;
  onChange: (value: PerPage) => void;
}

export function PageSizeSelect({ value, onChange }: Props) {
  return (
    <div className="flex items-center gap-2 text-sm text-muted-foreground">
      Rows per page
      <Select
        value={String(value)}
        onValueChange={next => {
          const parsed = PER_PAGE_OPTIONS.find(option => String(option) === next);
          if (parsed) onChange(parsed);
        }}
      >
        <SelectTrigger size="sm" aria-label="Rows per page">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {PER_PAGE_OPTIONS.map(option => (
            <SelectItem key={option} value={String(option)}>
              {option}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}
