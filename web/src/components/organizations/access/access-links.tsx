import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

export function AccessLinks() {
  return (
    <>
      <LinkButton native href={routes.auth.install} variant="outline">
        Install GitHub App
      </LinkButton>
      <LinkButton native href={routes.auth.login} variant="outline">
        Refresh GitHub access
      </LinkButton>
    </>
  );
}
