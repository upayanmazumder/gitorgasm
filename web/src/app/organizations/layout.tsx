import type { ReactNode } from 'react';
import { cookies } from 'next/headers';

import { AppShell } from '@/components/shell';

export default async function OrganizationsLayout({ children }: { children: ReactNode }) {
  // The generated sidebar persists its state in this cookie; reading it avoids a collapsed flash.
  const open = (await cookies()).get('sidebar_state')?.value !== 'false';
  return <AppShell defaultOpen={open}>{children}</AppShell>;
}
