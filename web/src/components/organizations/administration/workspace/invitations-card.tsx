import { SectionCard } from '@/components/common';

import { InvitationDirectory } from '../editor/invitation-directory';

export function InvitationsCard({ login }: { login: string }) {
  return (
    <SectionCard
      title="Pending invitations"
      description="People who were invited but haven't joined yet."
    >
      <InvitationDirectory login={login} />
    </SectionCard>
  );
}
