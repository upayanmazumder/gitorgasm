'use client';

import { Fragment, useState, type ReactNode } from 'react';

import {
  Table,
  TableBody,
  TableCaption,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';

import { DataTableRow } from './data-table-row';
import type { Column } from './data-table-types';

interface Props<T> {
  caption: string;
  columns: Column<T>[];
  rows: T[];
  getKey(row: T): string;
  empty?: ReactNode;
  rowExpansion?: (row: T) => ReactNode;
  rowLabel?: (row: T) => string;
}

export function DataTable<T>({
  caption,
  columns,
  rows,
  getKey,
  empty,
  rowExpansion,
  rowLabel,
}: Props<T>) {
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  if (rows.length === 0 && empty) return <>{empty}</>;

  const toggle = (key: string) =>
    setOpen(current => {
      const next = new Set(current);
      if (!next.delete(key)) next.add(key);
      return next;
    });

  return (
    <Table>
      <TableCaption className="sr-only">{caption}</TableCaption>
      <TableHeader>
        <TableRow>
          {rowExpansion && (
            <TableHead className="w-10">
              <span className="sr-only">Details</span>
            </TableHead>
          )}
          {columns.map(column => (
            <TableHead key={column.id} className={column.align === 'end' ? 'text-right' : ''}>
              {column.header}
            </TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map(row => {
          const key = getKey(row);
          return (
            <Fragment key={key}>
              <DataTableRow
                row={row}
                rowKey={key}
                columns={columns}
                expansion={rowExpansion}
                label={rowLabel?.(row) ?? key}
                open={open.has(key)}
                onToggle={toggle}
              />
            </Fragment>
          );
        })}
      </TableBody>
    </Table>
  );
}
