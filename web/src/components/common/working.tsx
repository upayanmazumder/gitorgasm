import type { ReactNode } from 'react';

import { MascotScene } from '@/components/mascot';
import { Card, CardContent } from '@/components/ui/card';
import { Progress, ProgressLabel, ProgressValue } from '@/components/ui/progress';

interface Props {
  title: string;
  description?: ReactNode;
  progress?: { done: number; total: number };
  children?: ReactNode;
}

export function Working({ title, description, progress, children }: Props) {
  return (
    <Card size="sm">
      <CardContent className="flex flex-col gap-(--card-spacing)">
        <div className="flex items-center gap-4">
          <MascotScene pose="play" size={72} />
          <div role="status" className="min-w-0 flex-1 space-y-1">
            <p className="font-semibold">{title}</p>
            {description && <div className="text-sm text-muted-foreground">{description}</div>}
            {progress && progress.total > 0 && (
              <Progress value={progress.done} max={progress.total} className="max-w-md pt-1">
                <ProgressLabel className="sr-only">Progress</ProgressLabel>
                <ProgressValue className="ml-auto text-sm tabular">
                  {() => `${progress.done} of ${progress.total}`}
                </ProgressValue>
              </Progress>
            )}
          </div>
        </div>
        {children}
      </CardContent>
    </Card>
  );
}
