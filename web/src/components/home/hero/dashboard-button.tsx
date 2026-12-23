'use client';

import type { ComponentProps } from 'react';

import { SignInButton } from '@/components/auth';
import { useSession } from '@/components/organizations/authorization';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

type Props = Pick<ComponentProps<typeof LinkButton>, 'size' | 'variant' | 'className'>;

// Renders the dashboard link only for a confirmed signed-in session; pending, failed, and signed-out states offer sign-in cleanly.
export function DashboardButton(props: Props) {
  const session = useSession();
  if (session.data) {
    return (
      <LinkButton href={routes.organizations} {...props}>
        Open dashboard
      </LinkButton>
    );
  }
  return (
    <SignInButton returnTo={routes.organizations} {...props}>
      Try it free
    </SignInButton>
  );
}
