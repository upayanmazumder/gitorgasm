import type { MouseEvent, ReactNode } from 'react';
import Link from 'next/link';

import type { StatusTone } from '@/components/common';

import type { OperationSummary } from '../data';
import { ACTION_LABELS } from '../draft';

export const STATUS: Record<OperationSummary['status'], { label: string; tone: StatusTone }> = {
  queued: { label: 'Waiting', tone: 'neutral' },
  planning: { label: 'Building preview', tone: 'working' },
  ready: { label: 'Preview ready', tone: 'info' },
  running: { label: 'Applying', tone: 'working' },
  completed: { label: 'Finished', tone: 'success' },
  interrupted: { label: 'Stopped', tone: 'error' },
};

export function requestTitle({ kind, team_slug, role }: OperationSummary) {
  if (kind === 'invite') return 'Invite to organization';
  if (kind === 'team_membership') return `Add to team ${team_slug}`;
  if (kind === 'organization_role') {
    return role === 'admin' ? 'Change role to Organization owner' : 'Change role to Member';
  }
  if (kind === 'team_member_removal') return `Remove from team ${team_slug}`;
  return ACTION_LABELS[kind];
}

interface Props {
  id: string;
  current: boolean;
  onOpen: (id: string) => void;
  children: ReactNode;
}

// Only an unmodified primary click opens the request in place. Other clicks keep link behavior.
export function RequestLink({ id, current, onOpen, children }: Props) {
  function open(event: MouseEvent<HTMLAnchorElement>) {
    if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey)
      return;
    event.preventDefault();
    onOpen(id);
  }

  return (
    <Link
      href={`?receipt=${id}`}
      aria-current={current ? 'true' : undefined}
      onClick={open}
      className="font-medium underline-offset-4 hover:underline"
    >
      {children}
    </Link>
  );
}
