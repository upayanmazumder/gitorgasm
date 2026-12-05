import { useState } from 'react';

import type { ScoreQuery, ScoreView } from '../data';
import { exportScores } from '../data/download';
import { defaultForm, toQuery } from '../form';
import { errorMessage } from './error-message';

export function useScoreExport(login: string, applied: ScoreQuery | null, onStart: () => void) {
  const [exporting, setExporting] = useState(false);
  const [exportError, setExportError] = useState('');
  async function exportCsv(view: ScoreView) {
    onStart();
    setExportError('');
    setExporting(true);
    try {
      await exportScores(login, view, applied ?? toQuery(defaultForm));
    } catch (error) {
      setExportError(errorMessage(error, "Couldn't export scores. Try again."));
    } finally {
      setExporting(false);
    }
  }
  return { exporting, exportError, exportCsv };
}
