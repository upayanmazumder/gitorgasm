import type { ReactNode } from 'react';

import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui';

import { AuditPanel } from '../audit';
import { InvitationsCard } from './invitations-card';
import { PeopleDirectory } from './people-directory';
import { usePeopleTab } from './people-tab';
import type { PeopleTab } from './types';

interface Props {
  login: string;
  // Omitted for owners who can read people but not change them.
  requests?: ReactNode;
}

export function PeopleTabs({ login, requests }: Props) {
  const [tab, setTab] = usePeopleTab();
  const value = !requests && tab === 'requests' ? 'members' : tab;
  return (
    <Tabs value={value} onValueChange={next => void setTab(next as PeopleTab)}>
      <TabsList>
        <TabsTrigger value="members">Members</TabsTrigger>
        {requests && <TabsTrigger value="requests">Requests</TabsTrigger>}
        <TabsTrigger value="audit">Audit</TabsTrigger>
      </TabsList>
      <TabsContent value="members" className="space-y-6 pt-4">
        <PeopleDirectory login={login} />
        <InvitationsCard login={login} />
      </TabsContent>
      {requests && (
        <TabsContent value="requests" className="pt-4">
          {requests}
        </TabsContent>
      )}
      <TabsContent value="audit" className="pt-4">
        <AuditPanel login={login} />
      </TabsContent>
    </Tabs>
  );
}
