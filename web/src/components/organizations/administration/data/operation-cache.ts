import type { QueryClient } from '@tanstack/react-query';

import { auditKeys, invitationKeys, memberKeys, operationKeys, teamKeys } from './keys';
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
  void client.invalidateQueries({ queryKey: auditKeys.list({ login }) });
  for (const queryKey of [memberKeys.lists(), teamKeys.lists(), invitationKeys.list({ login })]) {
    void client.invalidateQueries({ queryKey, refetchType: 'none' });
  }
}
