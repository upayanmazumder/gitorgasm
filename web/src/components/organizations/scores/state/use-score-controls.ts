import { useState } from 'react';

import { useOwnerAccess } from '../../authorization';
import { canonical, useScores, type ScoreQuery } from '../data';
import { defaultForm, lastYearForm, toQuery } from '../form';
import { DEFAULT_KEY, useDraft } from './draft';
import { formFromUrl, SCORE_PERIODS } from './score-url';
import { useAutoApply } from './use-auto-apply';
import { useLastShown } from './use-last-shown';
import { usePresetActions } from './use-preset-actions';
import { useScoreExport } from './use-score-export';
import { useScoreParams } from './use-score-params';

export function useScoreControls(login: string) {
  const params = useScoreParams();
  // The URL restores the period. A hand-typed invalid range keeps the default board and says why.
  const [restored] = useState(() => {
    const form = formFromUrl(params);
    try {
      const query = toQuery(form);
      return { form, applied: canonical(query) === DEFAULT_KEY ? null : query, error: '' };
    } catch (e) {
      return { form, applied: null, error: (e as Error).message };
    }
  });
  const [applied, setApplied] = useState<ScoreQuery | null>(restored.applied);
  const scores = useScores(login, {
    view: params.view,
    page: params.page,
    per_page: params.perPage,
    q: params.q,
    sort: params.sort,
    order: params.order,
    applied,
  });
  const owner = useOwnerAccess(login);
  const [form, setForm] = useState(restored.form);
  const [message, setMessage] = useState(restored.error);
  const { draft, dirty } = useDraft(form, applied);
  const { board } = scores;
  const presets = usePresetActions({
    scores,
    form,
    setForm,
    setMessage,
    refetchOwner: () => void owner.refetch(),
  });

  const { setPage, setPeriodParams } = params;
  function apply(query: ScoreQuery) {
    setApplied(canonical(query) === DEFAULT_KEY ? null : query);
    setPage(1);
    setPeriodParams({ period: urlPeriod(form.period), start: form.start, end: form.end });
  }
  const exporter = useScoreExport(login, applied, () => setMessage(''));
  const { pending: autoPending, markSettled } = useAutoApply(
    draft,
    query => {
      setMessage('');
      apply(query);
    },
    setMessage
  );
  // While a sync prepares new scores, the server answers with the last result of these filters.
  // Filters it has never scored wait, and the page keeps showing what it showed before.
  const { shown, waiting } = useLastShown(board);
  const showLastYear = () => {
    const asOf = shown?.state.data_as_of ?? shown?.period.end;
    const next = asOf && lastYearForm(form, asOf);
    if (next) setForm(next);
  };
  return {
    ...scores,
    ...presets,
    params,
    owner,
    form,
    setForm,
    applied,
    dirty,
    autoPending,
    waiting,
    message,
    setMessage,
    retry: () => void board.refetch(),
    ...exporter,
    showLastYear,
    tabs: {
      view: params.view,
      q: params.q,
      applied,
      onViewChange: params.setView,
      sort: { key: params.sort, order: params.order, onSortChange: params.setSort },
      onPageChange: params.setPage,
      onPerPageChange: params.setPerPage,
      onShowLastYear: showLastYear,
    },
    shown,
    stale: Boolean(
      shown && (shown.stale === true || shown.state.scored_generation !== shown.state.generation)
    ),
    calculating: applied !== null && board.isFetching && board.isPlaceholderData,
    // Export sends the applied query. It must match the form and the board on screen.
    exportReady: !autoPending && !dirty && 'query' in draft && !board.isPlaceholderData,
    reset: () => {
      markSettled(DEFAULT_KEY);
      setApplied(null);
      setForm(defaultForm);
      setPage(1);
      setPeriodParams({ period: null, start: null, end: null });
      setMessage('Showing default scores.');
    },
  };
}

function urlPeriod(period: string) {
  return (SCORE_PERIODS as readonly string[]).includes(period)
    ? (period as (typeof SCORE_PERIODS)[number])
    : null;
}
