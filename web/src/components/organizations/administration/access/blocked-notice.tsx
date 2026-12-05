import { ErrorState, SIGN_IN_WITH_GITHUB } from '@/components/common';
import { Button, LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

import { noticeCopy, type BlockedKind } from './access-copy';

interface Props {
  kind: BlockedKind;
  login: string;
  actorLogin: string;
  checking: boolean;
  onCheck: () => void;
}

function Action({ kind, login, checking, onCheck }: Omit<Props, 'actorLogin'>) {
  switch (kind) {
    case 'signed_out':
    case 'reauthorize':
      return (
        <LinkButton href={routes.auth.login} native>
          {SIGN_IN_WITH_GITHUB}
        </LinkButton>
      );
    case 'no_access':
      return <LinkButton href={routes.organizations}>Go to your organizations</LinkButton>;
    case 'not_owner':
    case 'unsupported_account':
      return (
        <LinkButton href={routes.org(login).overview} variant="outline">
          Go to overview
        </LinkButton>
      );
    case 'members_permission_required':
    case 'installation_suspended':
      return (
        <Button variant="outline" onClick={onCheck} disabled={checking}>
          Re-check access
        </Button>
      );
  }
}

export function BlockedNotice({ kind, login, actorLogin, checking, onCheck }: Props) {
  const { heading, body } = noticeCopy(kind, login, actorLogin);
  return (
    <ErrorState
      pose="shrug"
      title={heading}
      description={
        <span className="space-y-2">
          {body.map(text => (
            <span key={text} className="block">
              {text}
            </span>
          ))}
        </span>
      }
      action={<Action kind={kind} login={login} checking={checking} onCheck={onCheck} />}
    />
  );
}
