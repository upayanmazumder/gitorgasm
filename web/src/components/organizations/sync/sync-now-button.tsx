import { RefreshCw } from 'lucide-react';

import { Button } from '@/components/ui';

interface Props {
  compact: boolean;
  requesting: boolean;
  running: boolean;
  disabled: boolean;
  onClick: () => void;
}

export function SyncNowButton({ compact, requesting, running, disabled, onClick }: Props) {
  return (
    <Button
      size={compact ? 'sm' : 'default'}
      variant={compact ? 'outline' : 'default'}
      disabled={disabled || requesting || running}
      onClick={onClick}
    >
      <RefreshCw aria-hidden="true" className={running ? 'motion-safe:animate-spin' : undefined} />
      {requesting ? 'Starting sync…' : running ? 'Syncing…' : 'Sync now'}
    </Button>
  );
}
