import type { ReactNode } from 'react';
import { ChevronRight } from 'lucide-react';

import { Button } from '@/components/ui/button';
import { TableCell, TableRow } from '@/components/ui/table';
import { cn } from '@/lib/utils';

import type { Column } from './data-table-types';

interface Props<T> {
  row: T;
  rowKey: string;
  columns: Column<T>[];
  expansion?: (row: T) => ReactNode;
  label: string;
  open: boolean;
  onToggle(key: string): void;
}

export function DataTableRow<T>({
  row,
  rowKey,
  columns,
  expansion,
  label,
  open,
  onToggle,
}: Props<T>) {
  const detailsId = `details-${rowKey.replace(/[^a-zA-Z0-9_-]/g, '-')}`;

  return (
    <>
      <TableRow data-state={open ? 'open' : undefined}>
        {expansion && (
          <TableCell className="w-10">
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={`Show details for ${label}`}
              aria-expanded={open}
              aria-controls={open ? detailsId : undefined}
              onClick={() => onToggle(rowKey)}
            >
              <ChevronRight
                aria-hidden="true"
                className={cn(
                  'transition-transform motion-reduce:transition-none',
                  open && 'rotate-90'
                )}
              />
            </Button>
          </TableCell>
        )}
        {columns.map(column => (
          <TableCell
            key={column.id}
            className={cn(column.align === 'end' && 'text-right tabular', column.className)}
          >
            {column.cell(row)}
          </TableCell>
        ))}
      </TableRow>
      {expansion && open && (
        <TableRow id={detailsId} className="bg-muted/30 hover:bg-muted/30">
          <TableCell colSpan={columns.length + 1} className="whitespace-normal">
            {expansion(row)}
          </TableCell>
        </TableRow>
      )}
    </>
  );
}
