import { CheckboxField, Field, Input, NativeSelect, Textarea } from '@/components/ui';

import type { TeamPayload } from '../data/request-schema';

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
      <p className="text-sm text-muted-foreground">
        {create
          ? 'Name and privacy are required. Description is optional.'
          : 'Only checked fields change. Unchecked fields stay unchanged. An empty checked description intentionally clears it.'}
      </p>
      {!create && (
        <CheckboxField
          label="Change team name"
          checked={payload.name !== undefined}
          onChange={event => select('name', event.target.checked)}
        />
      )}
      {(create || payload.name !== undefined) && (
        <Field label="Team name">
          <Input
            maxLength={100}
            value={payload.name ?? ''}
            onChange={event => onChange({ ...payload, name: event.target.value })}
          />
        </Field>
      )}
      <CheckboxField
        label={create ? 'Include description' : 'Change description (empty clears it)'}
        checked={payload.description !== undefined}
        onChange={event => select('description', event.target.checked)}
      />
      {payload.description !== undefined && (
        <Field label="Team description">
          <Textarea
            maxLength={1024}
            value={payload.description}
            onChange={event => onChange({ ...payload, description: event.target.value })}
          />
        </Field>
      )}
      {!create && (
        <CheckboxField
          label="Change privacy"
          checked={payload.privacy !== undefined}
          onChange={event => select('privacy', event.target.checked)}
        />
      )}
      {(create || payload.privacy !== undefined) && (
        <Field label="Team privacy">
          <NativeSelect
            value={payload.privacy ?? ''}
            onChange={event =>
              onChange({
                ...payload,
                privacy: event.target.value === 'secret' ? 'secret' : 'closed',
              })
            }
          >
            <option value="" disabled>
              Choose privacy
            </option>
            <option value="closed">Closed</option>
            <option value="secret">Secret</option>
          </NativeSelect>
        </Field>
      )}
    </div>
  );
}
