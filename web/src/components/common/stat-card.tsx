import type { ReactNode } from 'react';
import Link from 'next/link';
import type { LucideIcon } from 'lucide-react';

import { Card } from '@/components/ui/card';
import { formatCount } from '@/utils/number';

interface Props {
  label: string;
  value: number | string;
  hint?: ReactNode;
  icon?: LucideIcon;
  href?: string;
}

export function StatCard({ label, value, hint, icon: Icon, href }: Props) {
  const body = (
    <Card size="sm" className="h-full px-4 transition-colors">
      <div className="flex items-center gap-3">
        {Icon && (
          <span className="flex size-8 items-center justify-center rounded-lg bg-muted">
            <Icon aria-hidden="true" className="size-4" />
          </span>
        )}
        <span className="text-sm text-muted-foreground">{label}</span>
      </div>
      <p className="text-2xl font-semibold tabular">
        {typeof value === 'number' ? formatCount(value) : value}
      </p>
      {hint && <div className="text-sm text-muted-foreground">{hint}</div>}
    </Card>
  );

  if (!href) return body;
  return (
    <Link href={href} className="block rounded-2xl [&:hover_[data-slot=card]]:bg-muted/40">
      {body}
    </Link>
  );
}
