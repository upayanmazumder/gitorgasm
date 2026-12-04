import { SectionCard } from '@/components/common';

import { FEATURE_LABELS, isEventRequirement, permissionLabel } from './access-labels';
import { CapabilityRow } from './capability-row';
import { PeopleCapability } from './people-capability';
import type { InstallationAccess } from './schemas';

type Feature = keyof InstallationAccess['capabilities'];

// A feature also depends on everything earlier in its chain.
const FEATURES: { key: Feature; needs: InstallationAccess['requirements'][number]['feature'][] }[] =
  [
    { key: 'sync', needs: ['sync'] },
    { key: 'ingest', needs: ['sync', 'ingest'] },
    { key: 'team_scores', needs: ['sync', 'ingest', 'team_scores'] },
    { key: 'people', needs: ['people'] },
  ];

function unavailableReason(access: InstallationAccess, needs: readonly string[]): string {
  if (access.suspended) return 'The app is suspended in this organization.';
  const missing = access.requirements.filter(
    requirement =>
      !isEventRequirement(requirement) &&
      !requirement.satisfied &&
      needs.includes(requirement.feature)
  );
  if (!missing.length) return 'GitHub has not allowed this.';
  return missing
    .map(
      item =>
        `Needs ${permissionLabel(item.key)} (${item.required}), has ${item.granted || 'none'}.`
    )
    .join(' ');
}

export function AccessCapabilities({
  login,
  access,
}: {
  login: string;
  access: InstallationAccess;
}) {
  return (
    <SectionCard
      title="What you can do"
      description="Features the app's access allows. App access doesn't make you an owner."
    >
      <ul className="space-y-4">
        {FEATURES.map(({ key, needs }) => {
          const available = access.capabilities[key];
          return (
            <CapabilityRow
              key={key}
              label={FEATURE_LABELS[key]}
              available={available}
              status={available ? 'Available' : 'Not available'}
              reason={available ? undefined : unavailableReason(access, needs)}
            />
          );
        })}
        <PeopleCapability login={login} />
      </ul>
    </SectionCard>
  );
}
