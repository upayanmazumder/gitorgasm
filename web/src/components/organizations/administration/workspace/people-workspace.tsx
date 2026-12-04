import type { Capability } from '../data';
import { RecentRequests } from '../history';
import { ChangeSheet } from './change-sheet';
import { PeopleTabs } from './people-tabs';
import { usePeopleWorkspace } from './use-people-workspace';

interface Props {
  login: string;
  capability: Capability;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function PeopleWorkspace({ login, capability, open, onOpenChange }: Props) {
  const workspace = usePeopleWorkspace(login, capability, { open, onOpenChange });
  return (
    <>
      <PeopleTabs
        login={login}
        requests={
          <RecentRequests
            login={login}
            receipt={workspace.receipt}
            active={workspace.operation.data}
            onOpen={workspace.openReceipt}
            register={workspace.register}
          />
        }
      />
      <ChangeSheet login={login} capability={capability} workspace={workspace} />
    </>
  );
}
