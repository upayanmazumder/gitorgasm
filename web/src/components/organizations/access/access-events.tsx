import { SectionCard, StatusLabel } from '@/components/common';

import { eventLabel, isEventRequirement } from './access-labels';
import type { InstallationAccess } from './schemas';

function missingEvents(access: InstallationAccess): string[] {
  const missing = access.requirements
    .filter(requirement => isEventRequirement(requirement) && !requirement.satisfied)
    .map(requirement => requirement.key);
  return [...new Set(missing)].filter(event => !access.events.includes(event));
}

function EventRow({ event, subscribed }: { event: string; subscribed: boolean }) {
  return (
    <li className="flex items-center justify-between gap-3 py-2">
      <span className="font-medium">{eventLabel(event)}</span>
      <StatusLabel tone={subscribed ? 'success' : 'warning'}>
        {subscribed ? 'Subscribed' : 'Not subscribed'}
      </StatusLabel>
    </li>
  );
}

export function AccessEvents({ access }: { access: InstallationAccess }) {
  const missing = missingEvents(access);
  const empty = !access.events.length && !missing.length;
  return (
    <SectionCard title="Events" description="GitHub events the app gets told about.">
      {empty ? (
        <p className="text-sm text-muted-foreground">The app gets no events.</p>
      ) : (
        <ul className="divide-y divide-border">
          {missing.map(event => (
            <EventRow key={`missing:${event}`} event={event} subscribed={false} />
          ))}
          {access.events.map(event => (
            <EventRow key={event} event={event} subscribed />
          ))}
        </ul>
      )}
    </SectionCard>
  );
}
