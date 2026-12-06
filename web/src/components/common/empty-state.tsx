import type { ReactNode } from 'react';

import { MascotScene, type MascotPose } from '@/components/mascot';
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty';
import { cn } from '@/lib/utils';

interface Props {
  pose: MascotPose;
  title: string;
  description?: ReactNode;
  action?: ReactNode;
  headingLevel?: 2 | 3;
  // A short block for pages whose main content sits below it, such as a progress panel.
  compact?: boolean;
}

export function EmptyState({
  pose,
  title,
  description,
  action,
  headingLevel = 2,
  compact = false,
}: Props) {
  const Heading = headingLevel === 2 ? 'h2' : 'h3';

  return (
    <Empty className={cn('border', compact && 'gap-3 p-6')}>
      <EmptyHeader>
        <EmptyMedia>
          <MascotScene pose={pose} size={compact ? 64 : 112} />
        </EmptyMedia>
        <EmptyTitle>
          <Heading>{title}</Heading>
        </EmptyTitle>
        {description && <EmptyDescription>{description}</EmptyDescription>}
      </EmptyHeader>
      {action && <EmptyContent>{action}</EmptyContent>}
    </Empty>
  );
}
