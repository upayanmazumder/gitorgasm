import {
  ChartColumn,
  FolderGit2,
  LayoutDashboard,
  ShieldCheck,
  Trophy,
  Users,
  type LucideIcon,
} from 'lucide-react';

export type SectionId = 'overview' | 'scores' | 'analytics' | 'repositories' | 'people' | 'access';

interface NavItem {
  id: SectionId;
  label: string;
  icon: LucideIcon;
}

export const NAV_GROUPS: readonly { label: string; items: readonly NavItem[] }[] = [
  {
    label: 'Insights',
    items: [
      { id: 'overview', label: 'Overview', icon: LayoutDashboard },
      { id: 'scores', label: 'Scores', icon: Trophy },
      { id: 'analytics', label: 'Analytics', icon: ChartColumn },
    ],
  },
  {
    label: 'Organization',
    items: [
      { id: 'repositories', label: 'Repositories', icon: FolderGit2 },
      { id: 'people', label: 'People', icon: Users },
      { id: 'access', label: 'Access', icon: ShieldCheck },
    ],
  },
];

// The only sections the public API serves.
export const PUBLIC_SECTIONS: readonly SectionId[] = ['overview', 'scores', 'repositories'];

export const SECTION_LABELS: Record<SectionId, string> = Object.fromEntries(
  NAV_GROUPS.flatMap(group => group.items.map(item => [item.id, item.label]))
) as Record<SectionId, string>;

const SECTIONS = new Set<string>(Object.keys(SECTION_LABELS));

// Contributor profiles belong to Analytics; anything unknown falls back to Overview.
export function activeSection(pathname: string, login: string): SectionId {
  const base = `/organizations/${encodeURIComponent(login)}`;
  const rest = pathname.startsWith(base) ? pathname.slice(base.length) : '';
  const segment = rest.split('/').filter(Boolean)[0];
  if (segment === 'contributors') return 'analytics';
  return segment && SECTIONS.has(segment) ? (segment as SectionId) : 'overview';
}

export function isContributorPath(pathname: string): boolean {
  return /\/contributors\/[^/]+/.test(pathname);
}
