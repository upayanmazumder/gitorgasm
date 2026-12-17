import { DataTable, type Column } from '@/components/common';
import { cn } from '@/lib/utils';
import { formatCount } from '@/utils/number';

import type { Counts } from '../data';
import { kindRows, type KindRow } from './breakdown-model';

// Kinds with no activity stay listed for completeness, dimmed and last.
const dim = (row: KindRow, text: string) => (
  <span className={cn(row.count === 0 && 'text-muted-foreground')}>{text}</span>
);

const columns: Column<KindRow>[] = [
  { id: 'kind', header: 'Activity', cell: row => dim(row, row.label) },
  {
    id: 'count',
    header: 'Contributions',
    align: 'end',
    cell: row => dim(row, formatCount(row.count)),
  },
  { id: 'share', header: 'Share', align: 'end', cell: row => dim(row, row.share) },
];

export function BreakdownTable({ counts }: { counts: Counts }) {
  return (
    <DataTable
      caption="Contributions by type"
      columns={columns}
      rows={kindRows(counts)}
      getKey={row => row.kind}
    />
  );
}
