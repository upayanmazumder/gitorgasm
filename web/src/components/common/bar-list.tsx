import type { ReactNode } from 'react';
import Link from 'next/link';

import { cn } from '@/lib/utils';

interface Item {
  key: string;
  label: ReactNode;
  value: number;
  href?: string;
}

interface Props {
  items: Item[];
  max?: number;
  valueLabel(value: number): string;
}

export function BarList({ items, max, valueLabel }: Props) {
  const top = max ?? Math.max(1, ...items.map(item => item.value));

  return (
    <ol className="space-y-3">
      {items.map((item, index) => (
        <li key={item.key} className="space-y-1">
          <div className="flex items-baseline justify-between gap-3 text-sm">
            <span className="min-w-0 truncate font-medium">
              {item.href ? (
                <Link href={item.href} className="underline-offset-4 hover:underline">
                  {item.label}
                </Link>
              ) : (
                item.label
              )}
            </span>
            <span className="shrink-0 text-muted-foreground tabular">{valueLabel(item.value)}</span>
          </div>
          <div aria-hidden="true" className="h-2 overflow-hidden rounded-full bg-chart-track">
            <div
              className={cn('h-full rounded-full', index === 0 ? 'bg-chart-3' : 'bg-chart-1')}
              style={{ width: `${Math.min(100, (item.value / top) * 100)}%` }}
            />
          </div>
        </li>
      ))}
    </ol>
  );
}
