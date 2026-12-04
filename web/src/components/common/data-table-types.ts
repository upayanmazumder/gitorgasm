import type { ReactNode } from 'react';

export interface Column<T> {
  id: string;
  header: string;
  cell(row: T): ReactNode;
  align?: 'start' | 'end';
  className?: string;
}
