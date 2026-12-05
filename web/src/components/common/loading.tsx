import { Card, CardContent } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';

import { StatGrid } from './stat-grid';

export function LoadingRows({ rows = 5, columns = 3 }: { rows?: number; columns?: number }) {
  return (
    <div role="status" aria-label="Loading" className="space-y-3">
      {Array.from({ length: rows }, (_, row) => (
        <div key={row} className="flex gap-4">
          {Array.from({ length: columns }, (_, column) => (
            <Skeleton key={column} className="h-5 flex-1" />
          ))}
        </div>
      ))}
    </div>
  );
}

export function LoadingCards({ count = 4 }: { count?: number }) {
  return (
    <div role="status" aria-label="Loading">
      <StatGrid>
        {Array.from({ length: count }, (_, index) => (
          <Card key={index} size="sm">
            <CardContent className="flex flex-col gap-(--card-spacing)">
              <Skeleton className="h-4 w-24" />
              <Skeleton className="h-8 w-16" />
            </CardContent>
          </Card>
        ))}
      </StatGrid>
    </div>
  );
}
