'use client';

import type { ComponentProps } from 'react';

import { SIGN_IN_WITH_GITHUB } from '@/components/common';
import { Button } from '@/components/ui';

import { useSignIn } from './sign-in-context';

type Props = Omit<ComponentProps<typeof Button>, 'onClick'> & { returnTo?: string };

export function SignInButton({ children = SIGN_IN_WITH_GITHUB, returnTo, ...props }: Props) {
  const { openSignIn } = useSignIn();
  return (
    <Button {...props} onClick={() => openSignIn(returnTo)}>
      {children}
    </Button>
  );
}
