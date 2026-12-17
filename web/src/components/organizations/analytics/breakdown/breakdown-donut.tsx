'use client';

import { Cell, Pie, PieChart } from 'recharts';

import { DataTable, type Column } from '@/components/common';
import {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from '@/components/ui';
import { formatCount } from '@/utils/number';

import type { Counts } from '../data';
import { eventTotal } from '../model/event-total';
import { NO_ACTIVITY, share, slices, type Slice } from './breakdown-model';

export function BreakdownDonut({ counts }: { counts: Counts }) {
  const data = slices(counts);
  const total = eventTotal(counts);
  const columns: Column<Slice>[] = [
    { id: 'label', header: 'Activity', cell: slice => slice.label },
    { id: 'count', header: 'Contributions', align: 'end', cell: s => formatCount(s.count) },
    { id: 'share', header: 'Share', align: 'end', cell: s => share(s.count, total) },
  ];
  const config = Object.fromEntries(
    data.map(slice => [slice.id, { label: slice.label, color: slice.color }])
  ) satisfies ChartConfig;
  if (data.length === 0) {
    return <p className="text-sm text-muted-foreground">{NO_ACTIVITY}</p>;
  }
  return (
    <div className="grid items-center gap-6 sm:grid-cols-2">
      {/* The sr-only table below carries the chart and its legend for assistive tech. */}
      <ChartContainer config={config} aria-hidden="true" className="mx-auto aspect-square h-56">
        <PieChart accessibilityLayer={false}>
          <ChartTooltip content={<ChartTooltipContent nameKey="id" hideLabel />} />
          <Pie
            data={data}
            dataKey="count"
            nameKey="id"
            innerRadius="60%"
            strokeWidth={2}
            rootTabIndex={-1}
          >
            {data.map(slice => (
              <Cell key={slice.id} fill={slice.color} />
            ))}
          </Pie>
        </PieChart>
      </ChartContainer>
      <ul className="space-y-2" aria-hidden="true">
        {data.map(slice => (
          <li key={slice.id} className="flex items-center gap-2 text-sm">
            <span
              aria-hidden="true"
              className="size-3 shrink-0 rounded-sm"
              style={{ backgroundColor: slice.color }}
            />
            <span className="flex-1 font-medium">{slice.label}</span>
            <span className="text-muted-foreground tabular">
              {formatCount(slice.count)} · {share(slice.count, total)}
            </span>
          </li>
        ))}
      </ul>
      <div className="sr-only [&_[data-slot=table-container]]:overflow-visible">
        <DataTable
          caption="Contributions by group"
          columns={columns}
          rows={data}
          getKey={s => s.id}
        />
      </div>
    </div>
  );
}
