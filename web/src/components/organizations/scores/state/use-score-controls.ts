import { useState } from 'react';

import { isApiError } from '@/api';

import { useOwnerAccess } from '../../authorization';
import { parseScoreQuery, useScores, type Preset, type ScoreResult, type ScoreView } from '../data';
import { exportScoreQuery, exportScores } from '../data/download';
import { defaultForm, fromQuery, toQuery } from '../form';
import { errorMessage } from './error-message';

export type ScoreControls = ReturnType<typeof useScoreControls>;

export function useScoreControls(login: string) {
  const scores = useScores(login);
  const owner = useOwnerAccess(login);
  const { daily, calculate, savePreset, removePreset, activatePreset } = scores;
  const [form, setForm] = useState(defaultForm);
  const [presetName, setPresetName] = useState('');
  const [message, setMessage] = useState('');
  const [custom, setCustom] = useState<ScoreResult | null>(null);
  const [exporting, setExporting] = useState(false);
  const [exportError, setExportError] = useState('');

  function presetFailure(error: unknown, fallback: string) {
    setMessage(errorMessage(error, fallback));
    if (isApiError(error) && error.status === 403) void owner.refetch();
  }

  function run(action: () => void) {
    setMessage('');
    try {
      action();
    } catch (error) {
      // Only first-party validation errors from toQuery reach here: they carry safe copy.
      setMessage(error instanceof Error ? error.message : 'Check the filters.');
    }
  }
  function load(preset: Preset) {
    setPresetName(preset.name);
    setForm(fromQuery(preset.query));
    setMessage('View loaded into the filters. Choose Show scores to see it.');
  }
  const submit = () => run(() => calculate.mutate(toQuery(form), { onSuccess: setCustom }));
  const save = () =>
    run(() =>
      savePreset.mutate(
        { name: presetName.trim(), query: toQuery(form) },
        {
          onSuccess: () => setMessage('View saved.'),
          onError: error => presetFailure(error, "Couldn't save the view."),
        }
      )
    );
  const remove = (name: string) =>
    removePreset.mutate(name, {
      onSuccess: () => {
        if (presetName.trim() === name) setPresetName('');
        setMessage('View deleted.');
      },
      onError: error => presetFailure(error, "Couldn't delete the view."),
    });
  const activate = (name: string) =>
    activatePreset.mutate(name, {
      onSuccess: () =>
        setMessage('View is now active. Current scores stay visible while the new rules run.'),
      onError: error => presetFailure(error, "Couldn't make the view active."),
    });
  const importQuery = (text: string) =>
    run(() => {
      setForm(fromQuery(parseScoreQuery(text)));
      setPresetName('');
      setMessage('Filters imported. Choose Show scores to see them.');
    });
  const exportQuery = () => run(() => exportScoreQuery(toQuery(form)));
  async function exportCsv(view: ScoreView) {
    setMessage('');
    setExportError('');
    setExporting(true);
    try {
      await exportScores(login, view, toQuery(form));
    } catch (error) {
      setExportError(errorMessage(error, "Couldn't export scores. Try again."));
    } finally {
      setExporting(false);
    }
  }
  const stale = Boolean(
    custom &&
    daily.data &&
    (custom.state.scored_generation !== daily.data.state.generation || !daily.data.fresh)
  );
  const shown = custom ?? daily.data;
  return {
    ...scores,
    owner,
    form,
    setForm,
    presetName,
    setPresetName,
    message,
    setMessage,
    submit,
    load,
    save,
    remove,
    activate,
    importQuery,
    exportQuery,
    exportCsv,
    exporting,
    exportError,
    shown,
    stale,
    reset: () => {
      setCustom(null);
      calculate.reset();
      setMessage('Showing default scores.');
    },
  };
}
