import { Notice } from '@/components/common';
import { Button } from '@/components/ui';

import { people, type DraftError } from '../draft';

const MESSAGES: Record<Exclude<DraftError, 'blocked_people'>, string> = {
  no_people: 'Add at least one person.',
  no_team: 'Choose a team.',
  no_role: 'Choose a role.',
  no_invitation: 'Choose an invitation.',
  invalid_fields:
    'Check the team fields. Names need 1–100 characters, descriptions at most 1024. Change at least one field.',
};

interface Props {
  errors: readonly DraftError[];
  blockedCount: number;
  onRemoveBlocked: () => void;
  register: (target: string) => (element: HTMLElement | null) => void;
}

export function DraftErrors({ errors, blockedCount, onRemoveBlocked, register }: Props) {
  if (errors.length === 0) return null;
  return (
    <div tabIndex={-1} ref={register('errors')} className="outline-none">
      <Notice tone="error" title="Fix these problems, then review again.">
        <ul className="list-disc space-y-2 pl-5">
          {errors.map(error =>
            error === 'blocked_people' ? (
              <li key={error}>
                Remove {people(blockedCount)} who can&apos;t be part of this change.
                <div className="pt-2">
                  <Button variant="outline" size="sm" onClick={onRemoveBlocked}>
                    Remove {people(blockedCount)}
                  </Button>
                </div>
              </li>
            ) : (
              <li key={error}>{MESSAGES[error]}</li>
            )
          )}
        </ul>
      </Notice>
    </div>
  );
}
