import type { Metadata } from 'next';

import { AccessView } from '@/components/organizations/access';
import { PublicSectionLocked } from '@/components/organizations/public';
import { getOrgAccess } from '@/components/organizations/sync/org-access';

interface Props {
  params: Promise<{ login: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Access · ${login}` };
}

export default async function Page({ params }: Props) {
  const { login } = await params;
  if ((await getOrgAccess(login)).mode === 'public') {
    return <PublicSectionLocked section="Access" />;
  }
  return <AccessView login={login} />;
}
