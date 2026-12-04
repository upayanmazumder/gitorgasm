import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import { PresetsSheet } from '../presets';

const presets = [
  { name: 'Default', query: {}, is_active: true },
  { name: 'Reviews', query: { filter: { preset: 'reviews' as const } }, is_active: false },
];
function setup(canManage: boolean, name = 'Reviews') {
  const onActivate = vi.fn();
  const onRemove = vi.fn();
  const onLoad = vi.fn();
  const onError = vi.fn();
  const onImport = vi.fn();
  render(
    <PresetsSheet
      open
      onOpenChange={vi.fn()}
      presets={presets}
      name={name}
      canManage={canManage}
      busy={false}
      onNameChange={vi.fn()}
      onLoad={onLoad}
      onSave={vi.fn()}
      onRemove={onRemove}
      onActivate={onActivate}
      onExport={vi.fn()}
      onImport={onImport}
      onError={onError}
    />
  );
  return { onActivate, onRemove, onLoad, onError, onImport };
}

describe('saved views sheet', () => {
  it('lets a nonowner inspect, load, and export but never change views', async () => {
    const { onLoad } = setup(false);
    const user = userEvent.setup();
    expect(screen.getByRole('dialog', { name: 'Saved views' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Export JSON' })).toBeEnabled();
    expect(screen.queryByLabelText('View name')).not.toBeInTheDocument();
    await user.click(
      screen.getByRole('button', { name: 'Show saved filters as JSON for Reviews' })
    );
    expect(screen.getByText(/"preset": "reviews"/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Copy JSON for Reviews' })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Actions for Reviews' }));
    expect(screen.queryByRole('menuitem', { name: 'Make active' })).not.toBeInTheDocument();
    await user.click(await screen.findByRole('menuitem', { name: 'Load' }));
    expect(onLoad).toHaveBeenCalledWith(presets[1]);
  });

  it('lets an owner make an inactive view active', async () => {
    const { onActivate } = setup(true);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Actions for Reviews' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Make active' }));
    expect(onActivate).toHaveBeenCalledWith('Reviews');
  });

  it('confirms before deleting a view', async () => {
    const { onRemove } = setup(true);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Actions for Reviews' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Delete' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Delete Reviews?' });
    expect(onRemove).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: 'Delete' }));
    expect(onRemove).toHaveBeenCalledWith('Reviews');
    expect(confirm).not.toBeInTheDocument();
  });

  it('protects Default and the active view', async () => {
    setup(true, 'Default');
    const user = userEvent.setup();
    expect(screen.getByRole('button', { name: 'Save current filters' })).toBeDisabled();
    expect(screen.getByText('Active')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Actions for Default' }));
    expect(await screen.findByRole('menuitem', { name: 'Make active' })).toHaveAttribute(
      'aria-disabled',
      'true'
    );
    expect(await screen.findByRole('menuitem', { name: 'Delete' })).toHaveAttribute(
      'aria-disabled',
      'true'
    );
  });

  it('rejects an oversized JSON file before reading or applying it', async () => {
    const { onError, onImport } = setup(false);
    const file = new File([' '.repeat(16 * 1024 + 1)], 'query.json', { type: 'application/json' });
    await userEvent.setup().upload(screen.getByLabelText('JSON file to import'), file);
    expect(onError).toHaveBeenCalledWith(expect.stringMatching(/16 KiB/));
    expect(onImport).not.toHaveBeenCalled();
  });
});
