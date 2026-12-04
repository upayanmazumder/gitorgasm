'use client';

import { useState } from 'react';

import { PageBody, PageHeader } from '@/components/common';

import { AccessGate, NewChangeButton } from './access';
import { PeopleWorkspace } from './workspace';

interface Props {
  login: string;
}

export function PeopleView({ login }: Props) {
  const [open, setOpen] = useState(false);
  return (
    <PageBody>
      <PageHeader
        title="People"
        description="Invite people, change roles, and manage teams. You'll see a preview before anything changes."
        actions={<NewChangeButton login={login} onClick={() => setOpen(true)} />}
      />
      <AccessGate login={login}>
        {capability => (
          <PeopleWorkspace
            login={login}
            capability={capability}
            open={open}
            onOpenChange={setOpen}
          />
        )}
      </AccessGate>
    </PageBody>
  );
}
