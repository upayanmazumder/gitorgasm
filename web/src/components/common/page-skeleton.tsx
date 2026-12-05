import { Skeleton } from '@/components/ui/skeleton';

import { LoadingCards } from './loading';

export function PageSkeleton({ height = 'h-64' }: { height?: 'h-64' | 'h-40' }) {
  return (
    <>
      <LoadingCards />
      <Skeleton className={height} />
    </>
  );
}
