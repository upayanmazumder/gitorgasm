import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import { DataTable } from '../data-table';
import type { Column, TableSort } from '../data-table-types';

interface Row {
  id: string;
  name: string;
  stars: number;
}

const COLUMNS: Column<Row>[] = [
  { id: 'name', header: 'Name', sortKey: 'name', cell: row => row.name },
  { id: 'stars', header: 'Stars', sortKey: 'stars', sortFirst: 'desc', cell: row => row.stars },
  { id: 'note', header: 'Note', cell: () => 'n/a' },
];

function setup(sort: Pick<TableSort, 'key' | 'order'>) {
  const onSortChange = vi.fn();
  render(
    <DataTable
      caption="Rows"
      columns={COLUMNS}
      rows={[{ id: '1', name: 'alpha', stars: 3 }]}
      getKey={row => row.id}
      sort={{ ...sort, onSortChange }}
    />
  );
  return { onSortChange, user: userEvent.setup() };
}

describe('DataTable sorting', () => {
  it('marks the active column and leaves unsortable columns plain', () => {
    setup({ key: 'name', order: 'asc' });
    expect(screen.getByRole('columnheader', { name: 'Name' })).toHaveAttribute(
      'aria-sort',
      'ascending'
    );
    expect(screen.getByRole('columnheader', { name: 'Stars' })).toHaveAttribute(
      'aria-sort',
      'none'
    );
    expect(screen.getByRole('columnheader', { name: 'Note' })).not.toHaveAttribute('aria-sort');
    expect(screen.queryByRole('button', { name: 'Note' })).toBeNull();
  });

  it('toggles the order of the active column', async () => {
    const { onSortChange, user } = setup({ key: 'name', order: 'asc' });
    await user.click(screen.getByRole('button', { name: 'Name' }));
    expect(onSortChange).toHaveBeenCalledWith('name', 'desc');
  });

  it('selects another column in its first direction', async () => {
    const { onSortChange, user } = setup({ key: 'name', order: 'asc' });
    await user.click(screen.getByRole('button', { name: 'Stars' }));
    expect(onSortChange).toHaveBeenCalledWith('stars', 'desc');
  });

  it('renders plain headers without a sort prop', () => {
    render(
      <DataTable caption="Rows" columns={COLUMNS} rows={[]} getKey={row => row.id} empty={null} />
    );
    expect(screen.queryByRole('button')).toBeNull();
  });
});
