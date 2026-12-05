'use client';

import { createContext, useContext, type ReactNode } from 'react';

// Public mode is an organization the visitor cannot read privately; only public sections show.
export type OrgMode = 'private' | 'public';

const OrgModeContext = createContext<OrgMode>('private');

export function OrgModeProvider({ mode, children }: { mode: OrgMode; children: ReactNode }) {
  return <OrgModeContext value={mode}>{children}</OrgModeContext>;
}

export function useOrgMode(): OrgMode {
  return useContext(OrgModeContext);
}
