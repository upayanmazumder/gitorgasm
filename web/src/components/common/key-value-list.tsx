import type { ReactNode } from 'react';

import { cn } from '@/lib/utils';

interface Props {
  items: { label: string; value: ReactNode }[];
  columns?: 1 | 2 | 3;
}

const GRID = { 1: '', 2: 'md:grid-cols-2', 3: 'md:grid-cols-2 lg:grid-cols-3' };

export function KeyValueList({ items, columns = 1 }: Props) {
  return (
    <dl className={cn('grid gap-x-6 gap-y-3', GRID[columns])}>
      {items.map(item => (
        <div key={item.label} className="min-w-0 space-y-0.5">
          <dt className="text-sm text-muted-foreground">{item.label}</dt>
          <dd className="wrap-anywhere">{item.value}</dd>
        </div>
      ))}
    </dl>
  );
}
