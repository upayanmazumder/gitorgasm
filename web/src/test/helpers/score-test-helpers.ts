import { screen } from '@testing-library/react';
import type { UserEvent } from '@testing-library/user-event';

const NAMES = ['acme/api', 'acme/frontend', 'acme/web'];

// The page of repositories the Repositories picker suggests.
export function repositoryOptions(names: readonly string[] = NAMES) {
  return {
    data: {
      data: names.map((full_name, index) => ({
        github_id: index + 1,
        name: full_name.split('/')[1]!,
        full_name,
        description: null,
        private: false,
        fork: false,
        archived: false,
        visibility: 'public',
        default_branch: 'main',
        language: null,
        stargazers: 0,
        pushed_at: null,
        synced_at: '2026-01-01T00:00:00Z',
      })),
      page: { page: 1, per_page: 25, total_items: names.length, total_pages: 1 },
    },
  };
}

// Opens the Repositories picker, picks one suggestion and closes the list.
export async function pickRepository(user: UserEvent, name: string) {
  await user.click(screen.getByLabelText('Repositories'));
  await user.click(await screen.findByRole('option', { name }));
  await user.keyboard('{Escape}');
}
