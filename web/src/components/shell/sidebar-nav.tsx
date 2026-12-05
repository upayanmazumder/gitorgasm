'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { Building2 } from 'lucide-react';

import { useOrganizationAuthorization } from '@/components/organizations/authorization';
import {
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSkeleton,
} from '@/components/ui/sidebar';
import { routes } from '@/lib/routes';

import { activeSection, NAV_GROUPS, PUBLIC_SECTIONS } from './nav-items';
import { useOrgMode } from './org-mode';

const ACTIVE =
  'relative data-active:bg-sidebar-accent data-active:font-semibold data-active:before:absolute data-active:before:inset-y-1.5 data-active:before:left-0 data-active:before:w-[3px] data-active:before:rounded-full data-active:before:bg-sidebar-primary';

export function OrgNav({ login }: { login: string }) {
  const pathname = usePathname();
  const current = activeSection(pathname, login);
  const links = routes.org(login);
  const mode = useOrgMode();
  const groups = NAV_GROUPS.map(group => ({
    ...group,
    items: group.items.filter(item => mode === 'private' || PUBLIC_SECTIONS.includes(item.id)),
  })).filter(group => group.items.length > 0);

  return groups.map(group => (
    <SidebarGroup key={group.label}>
      <SidebarGroupLabel className="text-sidebar-muted-foreground">{group.label}</SidebarGroupLabel>
      <SidebarGroupContent>
        <SidebarMenu>
          {group.items.map(item => {
            const active = current === item.id;
            return (
              <SidebarMenuItem key={item.id}>
                <SidebarMenuButton
                  isActive={active}
                  tooltip={item.label}
                  className={ACTIVE}
                  render={<Link href={links[item.id]} aria-current={active ? 'page' : undefined} />}
                >
                  <item.icon aria-hidden="true" />
                  <span>{item.label}</span>
                </SidebarMenuButton>
              </SidebarMenuItem>
            );
          })}
        </SidebarMenu>
      </SidebarGroupContent>
    </SidebarGroup>
  ));
}

export function OrgList() {
  const { organizations } = useOrganizationAuthorization();

  return (
    <SidebarGroup>
      <SidebarGroupLabel className="text-sidebar-muted-foreground">Organizations</SidebarGroupLabel>
      <SidebarGroupContent>
        <SidebarMenu>
          {organizations.isPending && organizations.fetchStatus !== 'idle' && (
            <SidebarMenuSkeleton showIcon />
          )}
          {organizations.data?.map(org => (
            <SidebarMenuItem key={org.login}>
              <SidebarMenuButton
                tooltip={org.login}
                className={ACTIVE}
                render={<Link href={routes.org(org.login).overview} />}
              >
                <Building2 aria-hidden="true" />
                <span>{org.login}</span>
              </SidebarMenuButton>
            </SidebarMenuItem>
          ))}
        </SidebarMenu>
      </SidebarGroupContent>
    </SidebarGroup>
  );
}
