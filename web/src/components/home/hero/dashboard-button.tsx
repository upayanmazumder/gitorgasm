'use client';

import type { ComponentProps } from 'react';

import { SignInButton } from '@/components/auth';
import { useSession } from '@/components/organizations/authorization';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

type Props = Pick<ComponentProps<typeof LinkButton>, 'size' | 'variant' | 'className'>;

// Signed-out visitors trigger GitHub sign-in with an action-forward CTA; signed-in visitors jump straight to the dashboard.
export function DashboardButton(props: Props) {
  const session = useSession();
  if (session.data === null) {
    return (
      <SignInButton returnTo={routes.organizations} {...props}>
        Try it free
      </SignInButton>
    );
  }
  return (
    <LinkButton href={routes.organizations} {...props}>
      Open dashboard
    </LinkButton>
  );
}
