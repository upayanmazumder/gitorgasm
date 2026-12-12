import { OrganizationsView } from '@/components/organizations/organizations-view';
import { renderWithProviders } from '@/test/render';

export const user = { github_id: 7, login: 'alice', name: 'Alice', avatar_url: null };
export const organization = {
  login: 'acme',
  github_id: 11,
  avatar_url: null,
  repository_count: 2,
  suspended: false,
  last_synced_at: null,
};

export function setup() {
  return renderWithProviders(<OrganizationsView />).client;
}
