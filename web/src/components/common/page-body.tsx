import type { ReactNode } from 'react';

import { cn } from '@/lib/utils';

interface Props {
  children: ReactNode;
  width?: 'default' | 'narrow';
}

// CSS entrance keeps server and client markup identical and drops out under reduced motion.
export function PageBody({ children, width = 'default' }: Props) {
  return (
    <div
      className={cn(
        'mx-auto w-full space-y-6 p-4 md:p-6 lg:p-8',
        'motion-safe:animate-in motion-safe:duration-200 motion-safe:fade-in-0 motion-safe:slide-in-from-bottom-2',
        width === 'narrow' ? 'max-w-3xl' : 'max-w-7xl'
      )}
    >
      {children}
    </div>
  );
}
