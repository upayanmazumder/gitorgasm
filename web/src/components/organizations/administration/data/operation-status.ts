import type { Operation } from './types';

export function isActive(operation: Pick<Operation, 'status'>) {
  return (
    operation.status === 'queued' ||
    operation.status === 'planning' ||
    operation.status === 'running'
  );
}
