import type { ComponentProps } from 'react';
import { ExternalLink as ExternalLinkIcon } from 'lucide-react';

import { NewTabHint } from '@/components/ui/new-tab-hint';
import { cn } from '@/lib/utils';

interface Props extends Omit<ComponentProps<'a'>, 'target' | 'rel'> {
  showIcon?: boolean;
}

export function ExternalLink({
  href,
  children,
  className,
  showIcon = true,
  ...anchorProps
}: Props) {
  return (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      className={cn(
        'inline-flex items-center gap-1.5 underline-offset-4 hover:underline',
        className
      )}
      {...anchorProps}
    >
      {children}
      {showIcon && (
        <ExternalLinkIcon aria-hidden="true" className="size-3.5 shrink-0 text-muted-foreground" />
      )}
      <NewTabHint />
    </a>
  );
}
