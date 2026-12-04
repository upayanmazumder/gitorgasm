import { Field, FieldDescription, FieldLabel, Input, Textarea } from '@/components/ui';

import type { TeamPayload } from '../data/request-schema';
import { CheckField } from './check-field';
import { PrivacySelect } from './privacy-select';

interface Props {
  create: boolean;
  payload: TeamPayload;
  onChange: (payload: TeamPayload) => void;
}

export function TeamPayloadFields({ create, payload, onChange }: Props) {
  function select(field: keyof TeamPayload, checked: boolean) {
    const next = { ...payload };
    if (!checked) delete next[field];
    else if (field === 'privacy') next.privacy = 'closed';
    else next[field] = '';
    onChange(next);
  }
  return (
    <div className="max-w-2xl space-y-4">
      <FieldDescription>
        {create
          ? 'Name and privacy are required. Description is optional.'
          : 'Only checked fields change. An empty checked description clears it.'}
      </FieldDescription>
      {!create && (
        <CheckField
          label="Change team name"
          checked={payload.name !== undefined}
          onChange={checked => select('name', checked)}
        />
      )}
      {(create || payload.name !== undefined) && (
        <Field>
          <FieldLabel htmlFor="people-team-name">Team name</FieldLabel>
          <Input
            id="people-team-name"
            maxLength={100}
            value={payload.name ?? ''}
            onChange={event => onChange({ ...payload, name: event.target.value })}
          />
        </Field>
      )}
      <CheckField
        label={create ? 'Include description' : 'Change description (empty clears it)'}
        checked={payload.description !== undefined}
        onChange={checked => select('description', checked)}
      />
      {payload.description !== undefined && (
        <Field>
          <FieldLabel htmlFor="people-team-description">Team description</FieldLabel>
          <Textarea
            id="people-team-description"
            maxLength={1024}
            value={payload.description}
            onChange={event => onChange({ ...payload, description: event.target.value })}
          />
        </Field>
      )}
      {!create && (
        <CheckField
          label="Change privacy"
          checked={payload.privacy !== undefined}
          onChange={checked => select('privacy', checked)}
        />
      )}
      {(create || payload.privacy !== undefined) && (
        <PrivacySelect
          value={payload.privacy ?? null}
          onChange={privacy => onChange({ ...payload, privacy })}
        />
      )}
    </div>
  );
}
