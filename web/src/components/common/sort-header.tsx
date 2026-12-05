import { ArrowDown, ArrowUp, ArrowUpDown } from 'lucide-react';

import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

import type { SortOrder } from './data-table-types';

interface Props {
  label: string;
  active: boolean;
  order: SortOrder;
  onClick(): void;
}

export function SortHeader({ label, active, order, onClick }: Props) {
  const Icon = !active ? ArrowUpDown : order === 'asc' ? ArrowUp : ArrowDown;
  return (
    <Button type="button" variant="ghost" size="sm" onClick={onClick} className="-mx-2">
      {label}
      <Icon aria-hidden="true" className={cn(!active && 'text-muted-foreground')} />
    </Button>
  );
}
