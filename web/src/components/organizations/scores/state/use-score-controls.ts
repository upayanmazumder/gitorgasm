import { useState } from 'react';

import { isApiError } from '@/api';

import { useOwnerAccess } from '../../authorization';
import { parseScoreQuery, useScores, type Preset, type ScoreResult, type ScoreView } from '../data';
import { exportScoreQuery, exportScores } from '../data/download';
import { defaultForm, fromQuery, toQuery } from '../form';
import { errorMessage } from './error-message';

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
      setMessage(error instanceof Error ? error.message : 'Check the scoring options.');
    }
  }
  function load(preset: Preset) {
    setPresetName(preset.name);
    setForm(fromQuery(preset.query));
    setMessage('Preset applied to the form. Choose Show scores to calculate this view.');
  }
  const submit = () => run(() => calculate.mutate(toQuery(form), { onSuccess: setCustom }));
  const save = () =>
    run(() =>
      savePreset.mutate(
        { name: presetName.trim(), query: toQuery(form) },
        {
          onSuccess: () => setMessage('Preset saved.'),
          onError: error => presetFailure(error, 'Could not save the preset.'),
        }
      )
    );
  const remove = () =>
    removePreset.mutate(presetName.trim(), {
      onSuccess: () => {
        setPresetName('');
        setMessage('Preset removed.');
      },
      onError: error => presetFailure(error, 'Could not remove the preset.'),
    });
  const activate = () =>
    activatePreset.mutate(presetName.trim(), {
      onSuccess: () =>
        setMessage(
          'Preset activated. Existing scores remain visible while the new rules are scored.'
        ),
      onError: error => presetFailure(error, 'Could not activate the preset.'),
    });
  const importQuery = (text: string) =>
    run(() => {
      setForm(fromQuery(parseScoreQuery(text)));
      setPresetName('');
      setMessage('Scoring options imported. Choose Show scores to calculate this view.');
    });
  const exportQuery = () => run(() => exportScoreQuery(toQuery(form)));
  async function exportCsv(view: ScoreView) {
    setMessage('');
    setExportError('');
    setExporting(true);
    try {
      await exportScores(login, view, toQuery(form));
    } catch (error) {
      setExportError(errorMessage(error, 'Could not export scores. Try again.'));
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
