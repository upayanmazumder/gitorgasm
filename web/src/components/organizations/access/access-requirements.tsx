'use client';

import { DataTable, SectionCard, StatusBadge, type Column } from '@/components/common';
import { Badge } from '@/components/ui';

import {
  FEATURE_LABELS,
  isEventRequirement,
  permissionLabel,
  type Requirement,
} from './access-labels';
import type { InstallationAccess } from './schemas';

const columns: Column<Requirement>[] = [
  {
    id: 'permission',
    header: 'Permission',
    cell: row => <span className="font-medium">{permissionLabel(row.key)}</span>,
  },
  { id: 'feature', header: 'Used for', cell: row => FEATURE_LABELS[row.feature] },
  {
    id: 'needed',
    header: 'Needed',
    cell: row => <Badge variant="secondary">{row.required}</Badge>,
  },
  {
    id: 'granted',
    header: 'Granted',
    cell: row => (
      <span className="inline-flex flex-wrap items-center gap-2">
        <StatusBadge tone={row.satisfied ? 'success' : 'error'}>
          {row.satisfied ? 'Granted' : 'Missing'}
        </StatusBadge>
        {!row.satisfied && row.granted && (
          <span className="text-sm text-muted-foreground">Has {row.granted}</span>
        )}
      </span>
    ),
  },
];

function grantedSummary(permissions: InstallationAccess['permissions']): string {
  const entries = Object.entries(permissions);
  if (!entries.length) return 'The app has no permissions.';
  const list = entries.map(([name, level]) => `${permissionLabel(name)} (${level})`).join(', ');
  return `All permissions the app has: ${list}.`;
}

export function AccessRequirements({ access }: { access: InstallationAccess }) {
  const rows = access.requirements.filter(requirement => !isEventRequirement(requirement));
  return (
    <SectionCard
      title="Permissions"
      description="What each feature needs from the GitHub App."
      footer={<p className="text-sm text-muted-foreground">{grantedSummary(access.permissions)}</p>}
    >
      <DataTable
        caption="GitHub App permissions each feature needs"
        columns={columns}
        rows={rows}
        getKey={row => `${row.feature}:${row.key}`}
        empty={<p className="text-sm text-muted-foreground">No permissions are needed.</p>}
      />
    </SectionCard>
  );
}
