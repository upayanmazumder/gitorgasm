import { useState } from 'react';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import axe from 'axe-core';
import { describe, expect, it, vi } from 'vitest';

import { RULE_PRESETS, RulesEditor } from '..';
import { rulesToText } from '../rules-text';

function Harness({ initial = '', onChange }: { initial?: string; onChange: (v: string) => void }) {
  const [value, setValue] = useState(initial);
  return (
    <RulesEditor
      value={value}
      onChange={next => {
        setValue(next);
        onChange(next);
      }}
    />
  );
}

const last = (spy: ReturnType<typeof vi.fn>) => JSON.parse(spy.mock.lastCall![0] as string);

describe('RulesEditor', () => {
  it('starts on the organization rules and fills a preset when one is picked', async () => {
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);
    const user = userEvent.setup();
    expect(screen.getByRole('button', { name: 'Organization rules' })).toHaveAttribute(
      'aria-pressed',
      'true'
    );
    expect(screen.queryByLabelText('Points for each of Commits')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Code first' }));
    expect(screen.getByLabelText('Points for each of PRs merged')).toHaveValue(6);
    await user.click(screen.getByRole('button', { name: 'Organization rules' }));
    expect(onChange).toHaveBeenLastCalledWith('');
  });

  it('edits points live, rejects invalid numbers and becomes custom', async () => {
    const onChange = vi.fn();
    render(<Harness initial={rulesToText(RULE_PRESETS[0].rules)} onChange={onChange} />);
    const user = userEvent.setup();
    const field = screen.getByLabelText('Points for each of Comments');
    await user.clear(field);
    await user.type(field, '-2');
    expect(screen.getByRole('alert')).toHaveTextContent('Use 0 or more.');
    expect(field).toHaveAttribute('aria-invalid', 'true');
    await user.clear(field);
    await user.type(field, '1.5');
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(last(onChange).basePoints).toContainEqual({ type: 'comment', points: 1.5 });
    expect(screen.getByText('Custom rules.')).toBeInTheDocument();
    await user.click(screen.getByRole('switch', { name: 'Merging your own pull request' }));
    expect(last(onChange).zeroPointConditions).toContainEqual({
      kind: 'self_merge',
      enabled: true,
    });
  });

  it('imports rules from JSON and reports JSON that cannot be used', async () => {
    const onChange = vi.fn();
    const { container } = render(<Harness onChange={onChange} />);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Import or export JSON' }));
    const box = screen.getByLabelText('Scoring rules (JSON)');
    await user.type(box, '{{"spamPenalty":0}');
    await user.click(screen.getByRole('button', { name: 'Apply JSON' }));
    expect(screen.getByRole('alert')).toHaveTextContent(/expected format/);
    expect(onChange).not.toHaveBeenCalled();
    await user.clear(box);
    await user.click(box);
    await user.paste(rulesToText(RULE_PRESETS[2].rules));
    await user.click(screen.getByRole('button', { name: 'Apply JSON' }));
    expect(screen.getByRole('button', { name: 'Review first' })).toHaveAttribute(
      'aria-pressed',
      'true'
    );
    const results = await axe.run(container, { rules: { 'color-contrast': { enabled: false } } });
    expect(results.violations).toEqual([]);
  });
});
