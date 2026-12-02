import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import { PresetsPanel } from '../presets';

const presets = [
  { name: 'Default', query: {}, is_active: true },
  { name: 'Reviews', query: { filter: { preset: 'reviews' as const } }, is_active: false },
];
function setup(canManage: boolean, name = 'Reviews') {
  const onActivate = vi.fn();
  const onError = vi.fn();
  const onImport = vi.fn();
  render(
    <PresetsPanel
      presets={presets}
      name={name}
      canManage={canManage}
      busy={false}
      onNameChange={vi.fn()}
      onLoad={vi.fn()}
      onSave={vi.fn()}
      onRemove={vi.fn()}
      onActivate={onActivate}
      onExport={vi.fn()}
      onImport={onImport}
      onError={onError}
    />
  );
  return { onActivate, onError, onImport };
}

describe('preset capabilities', () => {
  it('lets a nonowner inspect/apply/export but never mutate presets', () => {
    setup(false);
    expect(screen.getByLabelText('Select a preset')).toBeEnabled();
    expect(screen.getByText('Inspect saved query')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Export scoring options' })).toBeEnabled();
    expect(screen.queryByLabelText('Preset name')).not.toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Save preset|Activate preset|Remove preset/ })
    ).not.toBeInTheDocument();
  });

  it('lets an owner activate an inactive preset and protects Default', async () => {
    const { onActivate } = setup(true);
    await userEvent.setup().click(screen.getByRole('button', { name: 'Activate preset' }));
    expect(onActivate).toHaveBeenCalledOnce();
  });

  it('prevents Default changes and active-preset deletion', () => {
    setup(true, 'Default');
    expect(screen.getByRole('button', { name: 'Save preset' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Remove preset' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Activate preset' })).toBeDisabled();
    expect(screen.getByRole('option', { name: 'Default (active)' })).toBeInTheDocument();
  });

  it('rejects an oversized JSON file before reading or applying it', async () => {
    const { onError, onImport } = setup(false);
    const file = new File([' '.repeat(16 * 1024 + 1)], 'query.json', { type: 'application/json' });
    await userEvent.setup().upload(screen.getByLabelText('Import scoring options (JSON)'), file);
    expect(onError).toHaveBeenCalledWith(expect.stringMatching(/16 KiB/));
    expect(onImport).not.toHaveBeenCalled();
  });
});
