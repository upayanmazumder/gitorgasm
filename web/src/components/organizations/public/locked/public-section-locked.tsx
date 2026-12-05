'use client';

import { SignInButton } from '@/components/auth';
import { EmptyState, PageBody } from '@/components/common';

interface Props {
  section: string;
}

export function PublicSectionLocked({ section }: Props) {
  return (
    <PageBody>
      <EmptyState
        pose="shrug"
        title={`${section} is private`}
        description="Sign in with access to this organization to see it."
        action={<SignInButton />}
      />
    </PageBody>
  );
}
