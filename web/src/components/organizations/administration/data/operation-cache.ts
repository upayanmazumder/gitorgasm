import type { QueryClient } from '@tanstack/react-query';

import { auditKeys, memberKeys, operationKeys, teamKeys } from './keys';
import { isActive } from './operation-status';
import type { Operation } from './schemas';

export function invalidateSettledOperation(
  client: QueryClient,
  login: string,
  current: Operation,
  previous: Operation | undefined
) {
  if (isActive(current) || (previous && !isActive(previous))) return;
  void client.invalidateQueries({ queryKey: operationKeys.list({ login }) });
  void client.invalidateQueries({ queryKey: auditKeys.detail(login) });
  for (const queryKey of [
    memberKeys.lists(),
    teamKeys.lists(),
    ['administration-invitations', login],
  ]) {
    void client.invalidateQueries({ queryKey, refetchType: 'none' });
  }
}
