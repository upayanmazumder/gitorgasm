import type { ReactNode } from 'react';
import { ArrowRight, type LucideIcon } from 'lucide-react';

import { Card, CardContent } from '@/components/ui/card';
import { formatCount } from '@/utils/number';

import { CardLink } from './card-link';

interface Props {
  label: string;
  value: number | string;
  hint?: ReactNode;
  icon?: LucideIcon;
  href?: string;
}

export function StatCard({ label, value, hint, icon: Icon, href }: Props) {
  return (
    <Card size="sm" interactive={Boolean(href)} className="h-full">
      <CardContent className="flex flex-col gap-(--card-spacing)">
        <div className="flex items-center gap-3">
          {Icon && (
            <span className="flex size-8 items-center justify-center rounded-lg bg-muted">
              <Icon aria-hidden="true" className="size-4" />
            </span>
          )}
          <span className="text-sm text-muted-foreground">
            {href ? <CardLink href={href}>{label}</CardLink> : label}
          </span>
          {href && (
            <ArrowRight aria-hidden="true" className="ml-auto size-4 text-muted-foreground" />
          )}
        </div>
        <p className="text-2xl font-semibold tabular">
          {typeof value === 'number' ? formatCount(value) : value}
        </p>
        {hint && <div className="text-sm text-muted-foreground">{hint}</div>}
      </CardContent>
    </Card>
  );
}
