import type { ReactNode } from 'react';

import { EmptyState } from './empty-state';

interface Props {
  title: string;
  description?: ReactNode;
  action?: ReactNode;
  pose?: 'confused' | 'fallen' | 'shrug';
  headingLevel?: 2 | 3;
}

export function ErrorState({ pose = 'confused', ...props }: Props) {
  return (
    <div role="alert">
      <EmptyState pose={pose} {...props} />
    </div>
  );
}
