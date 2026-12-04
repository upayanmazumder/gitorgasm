'use client';

import Link from 'next/link';

import { BrandCat } from '@/components/mascot';
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarRail,
  useSidebar,
} from '@/components/ui/sidebar';
import { routes } from '@/lib/routes';

import { NavUser } from './nav-user';
import { OrgSwitcher } from './org-switcher';
import { OrgList, OrgNav } from './sidebar-nav';
import { useOrgLogin } from './use-org-login';

export function AppSidebar() {
  const login = useOrgLogin();
  const { state, isMobile } = useSidebar();
  const collapsed = state === 'collapsed' && !isMobile;

  return (
    <Sidebar collapsible="icon">
      <SidebarHeader className="gap-3">
        <div className="flex items-center gap-2 px-1 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0">
          <BrandCat collapsed={collapsed} />
          <Link
            href={routes.home}
            className="font-heading text-lg font-semibold group-data-[collapsible=icon]:hidden"
          >
            Gitorgasm
          </Link>
        </div>
        <OrgSwitcher login={login} />
      </SidebarHeader>
      <SidebarContent>{login ? <OrgNav login={login} /> : <OrgList />}</SidebarContent>
      <SidebarFooter>
        <NavUser />
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  );
}
