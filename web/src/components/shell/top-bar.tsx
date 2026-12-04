'use client';

import { Separator } from '@/components/ui/separator';
import { SidebarTrigger } from '@/components/ui/sidebar';

import { Crumbs } from './crumbs';
import { SyncIndicator } from './sync-indicator';
import { ThemeToggle } from './theme-toggle';
import { useOrgLogin } from './use-org-login';

export function TopBar() {
  const login = useOrgLogin();

  return (
    <header className="sticky top-0 z-20 flex h-14 shrink-0 items-center gap-2 border-b bg-background/95 px-3 backdrop-blur md:px-4">
      <SidebarTrigger aria-label="Toggle sidebar" />
      <Separator orientation="vertical" className="mx-1 h-5 data-vertical:self-center" />
      <Crumbs login={login} />
      <div className="ml-auto flex items-center gap-2">
        {login && <SyncIndicator login={login} />}
        <ThemeToggle />
      </div>
    </header>
  );
}
