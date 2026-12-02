'use client';

import { Button, Field, Input, NativeSelect, panelVariants } from '@/components/ui';

import type { Preset } from '../data';
import { QueryTransfer } from './query-transfer';

interface Props {
  presets: Preset[];
  name: string;
  onNameChange: (name: string) => void;
  onLoad: (preset: Preset) => void;
  onSave: () => void;
  onRemove: () => void;
  onActivate: () => void;
  onImport: (text: string) => void;
  onExport: () => void;
  onError: (message: string) => void;
  canManage: boolean;
  busy: boolean;
}

export function PresetsPanel({
  presets,
  name,
  onNameChange,
  onLoad,
  onSave,
  onRemove,
  onActivate,
  onImport,
  onExport,
  onError,
  canManage,
  busy,
}: Props) {
  const saved = presets.find(preset => preset.name === name.trim());
  const active = presets.find(preset => preset.is_active);
  const protectedPreset = name.trim() === 'Default';
  return (
    <section
      className={panelVariants({ className: 'space-y-4' })}
      aria-labelledby="presets-heading"
    >
      <h2 id="presets-heading">Saved presets</h2>
      {active && (
        <p>
          Active rules: <strong>{active.name}</strong>
        </p>
      )}
      <p className="text-muted-foreground">
        Apply a saved view to the form, then choose Show scores. Active presets supply global rules
        only; saved dates and filters stay view options.
      </p>
      <Field label="Select a preset">
        <NativeSelect
          value={saved ? name.trim() : ''}
          onChange={event => {
            const preset = presets.find(p => p.name === event.target.value);
            if (preset) onLoad(preset);
          }}
        >
          <option value="">Select saved options</option>
          {presets.map(preset => (
            <option key={preset.name} value={preset.name}>
              {preset.name}
              {preset.is_active ? ' (active)' : ''}
            </option>
          ))}
        </NativeSelect>
      </Field>
      {saved && (
        <details>
          <summary>Inspect saved query</summary>
          <pre className="mt-2 overflow-x-auto font-mono text-sm break-all whitespace-pre-wrap">
            {JSON.stringify(saved.query, null, 2)}
          </pre>
        </details>
      )}
      {canManage && (
        <>
          <Field label="Preset name">
            <Input
              value={name}
              maxLength={80}
              onChange={event => onNameChange(event.target.value)}
            />
          </Field>
          <div className="flex flex-wrap gap-3">
            <Button
              type="button"
              variant="outline"
              onClick={onSave}
              disabled={busy || !name.trim() || protectedPreset}
            >
              Save preset
            </Button>
            <Button
              type="button"
              variant="outline"
              onClick={onActivate}
              disabled={busy || !saved || saved.is_active}
            >
              Activate preset
            </Button>
            <Button
              type="button"
              variant="outline"
              onClick={onRemove}
              disabled={busy || !saved || saved.is_active || protectedPreset}
            >
              Remove preset
            </Button>
          </div>
        </>
      )}
      <QueryTransfer onImport={onImport} onExport={onExport} onError={onError} />
    </section>
  );
}
