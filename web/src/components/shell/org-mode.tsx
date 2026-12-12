'use client';

import { createContext, useContext, type ReactNode } from 'react';

import type { OrgMode } from './types';

const OrgModeContext = createContext<OrgMode>('private');

export function OrgModeProvider({ mode, children }: { mode: OrgMode; children: ReactNode }) {
  return <OrgModeContext value={mode}>{children}</OrgModeContext>;
}

export function useOrgMode(): OrgMode {
  return useContext(OrgModeContext);
}
