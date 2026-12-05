'use client';

import { useRouter } from 'next/navigation';
import { ChevronsUpDown, Download, LogOut, Palette, RefreshCw } from 'lucide-react';
import { useTheme } from 'next-themes';
import { toast } from 'sonner';

import { UserAvatar } from '@/components/common';
import { useOrganizationAuthorization } from '@/components/organizations/authorization';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { LinkButton } from '@/components/ui/link-button';
import { SidebarMenu, SidebarMenuButton, SidebarMenuItem } from '@/components/ui/sidebar';
import { routes } from '@/lib/routes';

export function NavUser() {
  const router = useRouter();
  const { theme, setTheme } = useTheme();
  const { session, logout, signedOut } = useOrganizationAuthorization();
  const user = session.data;

  if (signedOut) {
    return (
      <LinkButton
        native
        href={routes.auth.login}
        className="w-full group-data-[collapsible=icon]:hidden"
      >
        Sign in
      </LinkButton>
    );
  }
  if (!user) return null;

  const signOut = () =>
    logout.mutate(undefined, {
      onSuccess: () => router.push(routes.organizations),
      onError: () => toast.error('Could not sign out. Try again.'),
    });

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger render={<SidebarMenuButton size="lg" />}>
            <UserAvatar login={user.login} src={user.avatar_url} size="sm" />
            <span className="grid min-w-0 flex-1 text-left leading-tight">
              <span className="truncate font-medium">{user.name ?? user.login}</span>
              <span className="truncate text-sm text-sidebar-muted-foreground">@{user.login}</span>
            </span>
            <ChevronsUpDown aria-hidden="true" className="ml-auto" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" side="top" className="min-w-56">
            <DropdownMenuGroup>
              <DropdownMenuLabel>Signed in as @{user.login}</DropdownMenuLabel>
            </DropdownMenuGroup>
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                <Palette aria-hidden="true" />
                Theme
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent>
                <DropdownMenuRadioGroup value={theme ?? 'system'} onValueChange={setTheme}>
                  <DropdownMenuRadioItem value="light">Light</DropdownMenuRadioItem>
                  <DropdownMenuRadioItem value="dark">Dark</DropdownMenuRadioItem>
                  <DropdownMenuRadioItem value="system">System</DropdownMenuRadioItem>
                </DropdownMenuRadioGroup>
              </DropdownMenuSubContent>
            </DropdownMenuSub>
            <DropdownMenuSeparator />
            {/* eslint-disable-next-line jsx-a11y/anchor-has-content -- the menu item renders the children */}
            <DropdownMenuItem render={<a href={routes.auth.install} />}>
              <Download aria-hidden="true" />
              Install GitHub App
            </DropdownMenuItem>
            {/* eslint-disable-next-line jsx-a11y/anchor-has-content -- the menu item renders the children */}
            <DropdownMenuItem render={<a href={routes.auth.login} />}>
              <RefreshCw aria-hidden="true" />
              Refresh GitHub access
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem disabled={logout.isPending} onClick={signOut}>
              <LogOut aria-hidden="true" />
              {logout.isPending ? 'Signing out…' : 'Sign out'}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  );
}
