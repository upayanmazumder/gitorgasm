import { Button, panelVariants, StatusMessage } from '@/components/ui';

import { useAdministrationAccess } from '../administration/access/use-administration-access';
import type { InstallationAccess } from './schemas';

interface Props {
  login: string;
  access: InstallationAccess;
}

const features = [
  { key: 'sync', label: 'Repository metadata sync', required: ['sync'] },
  { key: 'ingest', label: 'Contribution ingestion', required: ['sync', 'ingest'] },
  { key: 'team_scores', label: 'Team scores', required: ['sync', 'ingest', 'team_scores'] },
  { key: 'people', label: 'People write permission', required: ['people'] },
] as const;

export function AccessCapabilities({ login, access }: Props) {
  const administration = useAdministrationAccess(login);
  return (
    <section className={panelVariants({ className: 'space-y-4 p-6' })}>
      <h2>Feature capabilities</h2>
      <dl className="space-y-4">
        {features.map(feature => {
          const missing = access.requirements.filter(
            requirement =>
              requirement.required !== 'subscribed' &&
              !requirement.satisfied &&
              feature.required.some(name => name === requirement.feature)
          );
          return (
            <div key={feature.key} className="space-y-1">
              <dt className="font-medium">{feature.label}</dt>
              <dd>{access.capabilities[feature.key] ? 'Available' : 'Unavailable'}</dd>
              {!access.capabilities[feature.key] && (
                <dd className="text-sm text-muted-foreground">
                  {access.suspended
                    ? 'The installation is suspended.'
                    : missing.length
                      ? missing
                          .map(
                            item =>
                              `${item.key} ${item.required} required (granted: ${item.granted || 'none'})`
                          )
                          .join('; ')
                      : 'GitHub has not granted this capability.'}
                </dd>
              )}
            </div>
          );
        })}
        <div className="space-y-1">
          <dt className="font-medium">Your People administration access</dt>
          <dd>
            {administration.isPending
              ? 'Checking current organization role…'
              : administration.isError
                ? 'Could not confirm your current organization role.'
                : administration.data.can_manage
                  ? 'Available to you as an organization Owner.'
                  : `Unavailable: ${administration.data.reason?.replaceAll('_', ' ') ?? 'not authorized'}.`}
          </dd>
        </div>
      </dl>
      {administration.isError && (
        <>
          <StatusMessage role="alert" tone="error">
            The role check failed; no Owner access is assumed.
          </StatusMessage>
          <Button
            variant="outline"
            disabled={administration.isFetching}
            onClick={() => void administration.refetch()}
          >
            Check role again
          </Button>
        </>
      )}
      <p className="text-sm text-muted-foreground">
        Missing webhook subscriptions are listed separately below. App permissions do not grant your
        account an organization Owner role.
      </p>
    </section>
  );
}
