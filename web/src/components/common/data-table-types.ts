import type { ReactNode } from 'react';

export type SortOrder = 'asc' | 'desc';

export interface Column<T> {
  id: string;
  header: string;
  cell(row: T): ReactNode;
  align?: 'start' | 'end';
  className?: string;
  // The server key that orders this column; set it only for columns the API can sort.
  sortKey?: string;
  // The direction a first click selects. Defaults to ascending.
  sortFirst?: SortOrder;
}

export interface TableSort {
  key: string;
  order: SortOrder;
  onSortChange(key: string, order: SortOrder): void;
}
