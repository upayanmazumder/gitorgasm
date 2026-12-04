import { EmptyState } from '@/components/common';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

export function SignInSection() {
  return (
    <EmptyState
      pose="wave"
      title="Sign in to get started"
      description="Use your GitHub account. We only read what the app is allowed to see."
      action={
        <LinkButton native href={routes.auth.login}>
          Sign in with GitHub
        </LinkButton>
      }
    />
  );
}
