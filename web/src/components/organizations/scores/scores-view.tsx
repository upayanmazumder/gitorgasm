'use client';

import { useState } from 'react';
import { Bookmark, Download } from 'lucide-react';

import { Notice, PageBody, PageHeader } from '@/components/common';
import { Button } from '@/components/ui';

import { processingProgress } from '../sync';
import type { ScoreView } from './data';
import { ScoreFilters } from './form';
import { ScoreResults } from './results';
import { ScoresColdState } from './scores-cold-state';
import { ScoresNotices } from './scores-notices';
import { ScoresPresets } from './scores-presets';
import { useScoreControls } from './state';

interface Props {
  login: string;
}

export function ScoresView({ login }: Props) {
  const controls = useScoreControls(login);
  const { daily, calculate, shown, sync } = controls;
  const [view, setView] = useState<ScoreView>('contributors');
  const [presetsOpen, setPresetsOpen] = useState(false);
  // A failed status read must not leave stale queue state on screen.
  const processing = processingProgress(sync.isError ? undefined : sync.data);
  const provisional = daily.data?.provisional === true;
  const message = controls.message && <Notice>{controls.message}</Notice>;
  return (
    <PageBody>
      <PageHeader
        title="Scores"
        description="Rank contributors, repositories, and teams for any period."
        actions={
          <>
            <Button variant="outline" onClick={() => setPresetsOpen(true)}>
              <Bookmark aria-hidden="true" />
              Saved views
            </Button>
            <Button
              variant="outline"
              onClick={() => void controls.exportCsv(view)}
              disabled={!shown || controls.exporting || provisional}
            >
              <Download aria-hidden="true" />
              {controls.exporting ? 'Exporting…' : 'Export CSV'}
            </Button>
          </>
        }
      />
      <ScoresColdState login={login} controls={controls} processing={processing} />
      <ScoresNotices controls={controls} provisional={provisional} />
      <ScoreFilters
        form={controls.form}
        onChange={controls.setForm}
        onSubmit={controls.submit}
        disabled={!shown || provisional}
        pending={calculate.isPending}
      />
      {!presetsOpen && message}
      {shown && (
        <ScoreResults
          login={login}
          result={shown}
          processing={processing}
          stale={controls.stale}
          pending={calculate.isPending}
          view={view}
          onViewChange={setView}
          onReset={controls.reset}
        />
      )}
      <ScoresPresets
        login={login}
        controls={controls}
        open={presetsOpen}
        onOpenChange={setPresetsOpen}
        message={presetsOpen && message}
      />
    </PageBody>
  );
}
