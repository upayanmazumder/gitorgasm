'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { ChevronsUpDown, LayoutGrid, Plus } from 'lucide-react';

import { UserAvatar } from '@/components/common';
import { useOrganizationAuthorization } from '@/components/organizations/authorization';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { SidebarMenu, SidebarMenuButton, SidebarMenuItem } from '@/components/ui/sidebar';
import { Skeleton } from '@/components/ui/skeleton';
import { routes } from '@/lib/routes';

import { activeSection } from './nav-items';

export function OrgSwitcher({ login }: { login: string | null }) {
  const pathname = usePathname();
  const { organizations, signedOut } = useOrganizationAuthorization();
  if (signedOut) return null;
  const section = login ? activeSection(pathname, login) : 'overview';
  const label = login ?? 'Choose organization';
  const current = organizations.data?.find(
    org => login !== null && org.login.toLowerCase() === login.toLowerCase()
  );

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger
            render={<SidebarMenuButton size="lg" className="data-popup-open:bg-sidebar-accent" />}
          >
            <UserAvatar login={login ?? '?'} githubId={current?.github_id} size="sm" />
            <span className="min-w-0 flex-1 truncate font-medium">{label}</span>
            <ChevronsUpDown aria-hidden="true" className="ml-auto" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="min-w-56">
            <DropdownMenuGroup>
              <DropdownMenuLabel>Organizations</DropdownMenuLabel>
              {organizations.isPending && organizations.fetchStatus !== 'idle' && (
                <Skeleton className="mx-2 my-1 h-6" />
              )}
              {organizations.data?.map(org => (
                <DropdownMenuItem
                  key={org.login}
                  render={<Link href={routes.org(org.login)[section]} />}
                >
                  <UserAvatar login={org.login} githubId={org.github_id} size="sm" />
                  {org.login}
                </DropdownMenuItem>
              ))}
            </DropdownMenuGroup>
            <DropdownMenuSeparator />
            <DropdownMenuItem render={<Link href={routes.organizations} />}>
              <LayoutGrid aria-hidden="true" />
              All organizations
            </DropdownMenuItem>
            <DropdownMenuItem
              // eslint-disable-next-line jsx-a11y/anchor-has-content -- the menu item renders the children
              render={<a href={routes.auth.install} target="_blank" rel="noopener noreferrer" />}
            >
              <Plus aria-hidden="true" />
              Add organization
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  );
}
