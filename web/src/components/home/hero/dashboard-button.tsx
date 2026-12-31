'use client';

import type { ComponentProps } from 'react';
import { ArrowRight } from 'lucide-react';

import { SignInButton } from '@/components/auth';
import { useSession } from '@/components/organizations/authorization';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

import styles from './hero.module.css';

interface Props extends Pick<ComponentProps<typeof LinkButton>, 'size' | 'variant' | 'className'> {
  showArrow?: boolean;
}

function SwapArrow() {
  return (
    <span aria-hidden="true" className={styles.arrowSlot}>
      <ArrowRight className={styles.arrowOutgoing} />
      <ArrowRight className={styles.arrowIncoming} />
    </span>
  );
}

// Renders the dashboard link only for a confirmed signed-in session; pending, failed, and signed-out states offer sign-in cleanly.
export function DashboardButton({ showArrow = false, ...props }: Props) {
  const session = useSession();
  if (session.data) {
    return (
      <LinkButton href={routes.organizations} {...props}>
        <span>Open dashboard</span>
        {showArrow && <SwapArrow />}
      </LinkButton>
    );
  }
  return (
    <SignInButton returnTo={routes.organizations} {...props}>
      <span>Try it free</span>
      {showArrow && <SwapArrow />}
    </SignInButton>
  );
}
