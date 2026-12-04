'use client';

import type { ReactNode } from 'react';

import { LoadingRows } from '@/components/common';

import { ReadError } from '../feedback';
import { PresetsSheet } from './presets';
import type { ScoreControls } from './state';

interface Props {
  login: string;
  controls: ScoreControls;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  message: ReactNode;
}

export function ScoresPresets({ login, controls, open, onOpenChange, message }: Props) {
  const { presets, owner, savePreset, removePreset, activatePreset } = controls;
  return (
    <PresetsSheet
      open={open}
      onOpenChange={onOpenChange}
      presets={presets.data ?? []}
      feedback={
        <>
          {message}
          {presets.isPending && <LoadingRows rows={3} columns={1} />}
          {presets.isError && (
            <ReadError
              error={presets.error}
              subject="saved views"
              org={login}
              retrying={presets.isFetching}
              onRetry={() => void presets.refetch()}
              retryLabel="Try loading views again"
            />
          )}
        </>
      }
      name={controls.presetName}
      onNameChange={controls.setPresetName}
      onLoad={preset => {
        controls.load(preset);
        onOpenChange(false);
      }}
      onSave={controls.save}
      onRemove={controls.remove}
      onActivate={controls.activate}
      onImport={controls.importQuery}
      onExport={controls.exportQuery}
      onError={controls.setMessage}
      canManage={owner.data === true && !owner.isError}
      busy={savePreset.isPending || removePreset.isPending || activatePreset.isPending}
    />
  );
}
