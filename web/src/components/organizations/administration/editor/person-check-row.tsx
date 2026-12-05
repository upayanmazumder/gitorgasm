import { useId, type ReactNode } from 'react';

import { UserAvatar } from '@/components/common';
import { Checkbox } from '@/components/ui';

interface Props {
  login: string;
  githubId?: number;
  label: string;
  checked: boolean;
  disabled: boolean;
  meta?: ReactNode;
  // Read as the checkbox description, for example why it is disabled.
  help?: string;
  onCheckedChange: (checked: boolean) => void;
}

export function PersonCheckRow({
  login,
  githubId,
  label,
  checked,
  disabled,
  meta,
  help,
  onCheckedChange,
}: Props) {
  const id = useId();
  return (
    <li>
      <label
        htmlFor={id}
        className="flex items-center gap-3 px-4 py-2.5 has-data-disabled:cursor-not-allowed has-data-disabled:opacity-60"
      >
        <Checkbox
          id={id}
          checked={checked}
          disabled={disabled}
          aria-labelledby={`${id}-name`}
          aria-describedby={help ? `${id}-help` : undefined}
          onCheckedChange={onCheckedChange}
        />
        <UserAvatar login={login} githubId={githubId} size="sm" />
        <span className="min-w-0 flex-1">
          <span id={`${id}-name`} className="block font-medium wrap-anywhere">
            {label}
          </span>
          {help && (
            <span id={`${id}-help`} className="block text-sm text-muted-foreground">
              {help}
            </span>
          )}
        </span>
        {meta}
      </label>
    </li>
  );
}
