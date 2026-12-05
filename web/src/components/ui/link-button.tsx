import type { ComponentProps } from 'react';
import Link from 'next/link';
import type { VariantProps } from 'class-variance-authority';

import { cn } from '@/lib/utils';

import { buttonVariants } from './button';
import { NewTabHint } from './new-tab-hint';

interface Props
  extends
    Omit<ComponentProps<'a'>, 'href' | 'target' | 'rel'>,
    VariantProps<typeof buttonVariants> {
  href: string;
  // Auth routes are API redirects; next/link would try to prefetch and client-route them.
  native?: boolean;
  // Links to another site open in a new tab and are always native anchors.
  external?: boolean;
}

export function LinkButton({
  href,
  native = false,
  external = false,
  variant,
  size,
  className,
  children,
  ...props
}: Props) {
  const classes = cn(buttonVariants({ variant, size }), className);

  if (external) {
    return (
      <a href={href} target="_blank" rel="noopener noreferrer" className={classes} {...props}>
        {children}
        <NewTabHint />
      </a>
    );
  }

  return native ? (
    <a href={href} className={classes} {...props}>
      {children}
    </a>
  ) : (
    <Link href={href} className={classes} {...props}>
      {children}
    </Link>
  );
}
