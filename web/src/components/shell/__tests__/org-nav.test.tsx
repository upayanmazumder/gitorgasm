import { render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { SidebarProvider } from '@/components/ui/sidebar';
import { TooltipProvider } from '@/components/ui/tooltip';

import { OrgModeProvider } from '../org-mode';
import { OrgNav } from '../sidebar-nav';
import type { OrgMode } from '../types';

vi.mock('next/navigation', () => ({ usePathname: () => '/organizations/globex' }));

function renderNav(mode: OrgMode) {
  render(
    <OrgModeProvider mode={mode}>
      <TooltipProvider>
        <SidebarProvider>
          <OrgNav login="globex" />
        </SidebarProvider>
      </TooltipProvider>
    </OrgModeProvider>
  );
}

beforeEach(() => {
  vi.stubGlobal('matchMedia', () => ({
    matches: false,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
});

describe('OrgNav', () => {
  it('lists every section in private mode', () => {
    renderNav('private');

    for (const name of ['Overview', 'Scores', 'Analytics', 'Repositories', 'People', 'Access']) {
      expect(screen.getByRole('link', { name })).toBeInTheDocument();
    }
  });

  it('lists only public sections in public mode', () => {
    renderNav('public');

    for (const name of ['Overview', 'Scores', 'Repositories']) {
      expect(screen.getByRole('link', { name })).toBeInTheDocument();
    }
    for (const name of ['Analytics', 'People', 'Access']) {
      expect(screen.queryByRole('link', { name })).not.toBeInTheDocument();
    }
  });
});
