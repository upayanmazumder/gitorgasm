import type { ReactNode } from 'react';

import { cn } from '@/lib/utils';

import { detailsIdFor, DetailsToggle } from './data-table-row';
import type { Column } from './data-table-types';

interface Props<T> {
  caption: string;
  columns: Column<T>[];
  rows: T[];
  getKey(row: T): string;
  rowExpansion?: (row: T) => ReactNode;
  rowLabel?: (row: T) => string;
  open: ReadonlySet<string>;
  onToggle(key: string): void;
}

// The first column titles each card; every other column becomes a label and value line.
export function DataTableCards<T>({
  caption,
  columns,
  rows,
  getKey,
  rowExpansion,
  rowLabel,
  open,
  onToggle,
}: Props<T>) {
  const [first, ...rest] = columns;
  return (
    <ul className="space-y-3" aria-label={caption}>
      {rows.map(row => {
        const key = getKey(row);
        const expanded = open.has(key);
        const detailsId = detailsIdFor(key);
        return (
          <li key={key}>
            <div className="space-y-3 rounded-xl border bg-card p-4">
              <div className="flex items-start justify-between gap-3">
                <div className="min-w-0 font-medium">{first?.cell(row)}</div>
                {rowExpansion && (
                  <DetailsToggle
                    label={rowLabel?.(row) ?? key}
                    open={expanded}
                    detailsId={detailsId}
                    onClick={() => onToggle(key)}
                  />
                )}
              </div>
              {rest.map(column => (
                <div key={column.id} className="flex items-baseline justify-between gap-3">
                  <span className="text-sm text-muted-foreground">{column.header}</span>
                  <span className={cn('min-w-0 text-right', column.align === 'end' && 'tabular')}>
                    {column.cell(row)}
                  </span>
                </div>
              ))}
              {rowExpansion && expanded && (
                <div id={detailsId} className="border-t pt-3">
                  {rowExpansion(row)}
                </div>
              )}
            </div>
          </li>
        );
      })}
    </ul>
  );
}
