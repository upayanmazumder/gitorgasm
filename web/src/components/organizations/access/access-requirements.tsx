import { panelVariants } from '@/components/ui';

import type { InstallationAccess } from './schemas';

interface Props {
  access: InstallationAccess;
}

export function AccessRequirements({ access }: Props) {
  return (
    <section className={panelVariants({ className: 'space-y-6 p-6' })}>
      <h2>Required and granted access</h2>
      <div className="overflow-x-auto">
        <table className="w-full text-left text-sm">
          <caption className="sr-only">
            GitHub App permissions and event requirements by feature
          </caption>
          <thead>
            <tr className="border-b border-border">
              <th className="p-3">Feature</th>
              <th className="p-3">Permission or event</th>
              <th className="p-3">Required</th>
              <th className="p-3">Granted</th>
              <th className="p-3">Status</th>
            </tr>
          </thead>
          <tbody>
            {access.requirements.map(requirement => (
              <tr
                key={`${requirement.feature}:${requirement.key}`}
                className="border-b border-border"
              >
                <td className="p-3">{requirement.feature.replaceAll('_', ' ')}</td>
                <th scope="row" className="p-3 font-medium">
                  {requirement.key}
                </th>
                <td className="p-3">{requirement.required}</td>
                <td className="p-3">{requirement.granted || 'Not granted'}</td>
                <td className="p-3">{requirement.satisfied ? 'Satisfied' : 'Missing'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="space-y-3">
        <h3>All granted permissions</h3>
        {Object.keys(access.permissions).length ? (
          <ul className="space-y-2">
            {Object.entries(access.permissions).map(([name, level]) => (
              <li key={name}>
                {name}: {level}
              </li>
            ))}
          </ul>
        ) : (
          <p>No permissions granted.</p>
        )}
      </div>
      <div className="space-y-3">
        <h3>Subscribed events</h3>
        <p className="break-words">
          {access.events.length ? access.events.join(', ') : 'No subscribed events.'}
        </p>
      </div>
    </section>
  );
}
