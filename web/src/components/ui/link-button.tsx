import type { ComponentProps } from 'react';
import Link from 'next/link';
import type { VariantProps } from 'class-variance-authority';

import { cn } from '@/lib/utils';

import { buttonVariants } from './button';

interface Props extends Omit<ComponentProps<'a'>, 'href'>, VariantProps<typeof buttonVariants> {
  href: string;
  // Auth routes are API redirects; next/link would try to prefetch and client-route them.
  native?: boolean;
}

export function LinkButton({ href, native = false, variant, size, className, ...props }: Props) {
  const classes = cn(buttonVariants({ variant, size }), className);

  return native ? (
    // eslint-disable-next-line jsx-a11y/anchor-has-content -- children arrive through props
    <a href={href} className={classes} {...props} />
  ) : (
    <Link href={href} className={classes} {...props} />
  );
}
