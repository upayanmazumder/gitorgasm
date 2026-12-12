import type { TABS } from './people-tab';
import type { usePeopleWorkspace } from './use-people-workspace';

export type ChangeStep = 'setup' | 'review' | 'confirm' | 'progress';

export type PeopleTab = (typeof TABS)[number];

export type PeopleWorkspaceState = ReturnType<typeof usePeopleWorkspace>;
