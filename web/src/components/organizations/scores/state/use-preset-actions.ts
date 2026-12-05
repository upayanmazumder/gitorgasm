import { useState } from 'react';

import { isApiError } from '@/api';

import { parseScoreQuery, type Preset } from '../data';
import { exportScoreQuery } from '../data/download';
import type { useScores } from '../data/use-scores';
import { fromQuery, toQuery, type ScoreFormValues } from '../form';
import { errorMessage } from './error-message';

interface Args {
  scores: ReturnType<typeof useScores>;
  form: ScoreFormValues;
  setForm: (form: ScoreFormValues) => void;
  setMessage: (message: string) => void;
  refetchOwner: () => void;
}

export function usePresetActions(args: Args) {
  const { scores, form, setForm, setMessage, refetchOwner } = args;
  const { savePreset, removePreset, activatePreset } = scores;
  const [presetName, setPresetName] = useState('');

  function failure(error: unknown, fallback: string) {
    setMessage(errorMessage(error, fallback));
    if (isApiError(error) && error.status === 403) refetchOwner();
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
  const load = (preset: Preset) => {
    setPresetName(preset.name);
    setForm(fromQuery(preset.query));
    setMessage('View loaded into the filters. Choose Apply to see it.');
  };
  const save = () =>
    run(() =>
      savePreset.mutate(
        { name: presetName.trim(), query: toQuery(form) },
        {
          onSuccess: () => setMessage('View saved.'),
          onError: error => failure(error, "Couldn't save the view."),
        }
      )
    );
  const remove = (name: string) =>
    removePreset.mutate(name, {
      onSuccess: () => {
        if (presetName.trim() === name) setPresetName('');
        setMessage('View deleted.');
      },
      onError: error => failure(error, "Couldn't delete the view."),
    });
  const activate = (name: string) =>
    activatePreset.mutate(name, {
      onSuccess: () =>
        setMessage('View is now active. Current scores stay visible while the new rules run.'),
      onError: error => failure(error, "Couldn't make the view active."),
    });
  const importQuery = (text: string) =>
    run(() => {
      setForm(fromQuery(parseScoreQuery(text)));
      setPresetName('');
      setMessage('Filters imported. Choose Apply to see them.');
    });
  const exportQuery = () => run(() => exportScoreQuery(toQuery(form)));
  return { presetName, setPresetName, load, save, remove, activate, importQuery, exportQuery };
}
