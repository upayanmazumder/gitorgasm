'use client';

import { SignInButton } from '@/components/auth';
import { Notice } from '@/components/common';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

interface Props {
  login: string;
  source: 'installation' | 'report';
}

export function PublicDataNotice({ login, source }: Props) {
  if (source === 'installation') {
    return (
      <Notice
        tone="info"
        title="Public repositories only"
        action={
          <SignInButton variant="outline" size="sm">
            Sign in
          </SignInButton>
        }
      >
        Private repositories, members, and teams are hidden. Sign in with access to {login} to see
        everything.
      </Notice>
    );
  }
  return (
    <Notice
      tone="warning"
      title="Partial data"
      action={
        <LinkButton external variant="outline" size="sm" href={routes.auth.install}>
          Install GitHub App
        </LinkButton>
      }
    >
      Gitorgasm isn&apos;t installed on {login}, so this report only covers public GitHub activity
      from the last 30 days, across its most recently active public repositories. Busy repositories
      may be sampled. Install the app for the full picture.
    </Notice>
  );
}
