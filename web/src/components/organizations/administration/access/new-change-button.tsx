import { UserPlus } from 'lucide-react';

import { Button, Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui';

import { blockedKind, noticeCopy } from './access-copy';
import { useAdministrationAccess } from './use-administration-access';

interface Props {
  login: string;
  onClick: () => void;
}

// Shares the access query with AccessGate, so it never sends a second request.
export function NewChangeButton({ login, onClick }: Props) {
  const access = useAdministrationAccess(login);
  const { data, error } = access;
  const blocked = blockedKind(error, data);
  const reason = blocked
    ? noticeCopy(blocked, login, data?.actor.login ?? '').heading
    : !data
      ? access.isPending
        ? 'Checking your access…'
        : 'Could not check your access.'
      : null;
  const content = (
    <>
      <UserPlus aria-hidden="true" />
      New change
    </>
  );

  if (reason === null) return <Button onClick={onClick}>{content}</Button>;
  return (
    <Tooltip>
      <TooltipTrigger render={<Button disabled focusableWhenDisabled />}>{content}</TooltipTrigger>
      <TooltipContent>{reason}</TooltipContent>
    </Tooltip>
  );
}
