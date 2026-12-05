'use client';

import { useState } from 'react';
import { Bookmark, Download } from 'lucide-react';

import { isOrganizationMissing } from '@/api';
import { Notice, PageBody, PageHeader } from '@/components/common';
import { Button } from '@/components/ui';

import { processingProgress } from '../sync';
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
  const { board, shown, sync, params } = controls;
  const [presetsOpen, setPresetsOpen] = useState(false);
  // A failed status read must not leave stale queue state on screen.
  const processing = processingProgress(sync.isError ? undefined : sync.data);
  const provisional = board.data?.provisional === true;
  const message = controls.message && <Notice>{controls.message}</Notice>;
  return (
    <PageBody>
      <PageHeader
        title="Scores"
        description={
          isOrganizationMissing(board.error)
            ? undefined
            : 'Rank contributors, repositories, and teams for any period.'
        }
        actions={
          <>
            <Button variant="outline" onClick={() => setPresetsOpen(true)}>
              <Bookmark aria-hidden="true" />
              Saved views
            </Button>
            <Button
              variant="outline"
              onClick={() => void controls.exportCsv(params.view)}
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
        disabled={provisional}
        pending={controls.calculating}
      />
      {controls.dirty && !controls.autoPending && (
        <Notice
          action={
            <Button size="sm" onClick={controls.submit}>
              Apply
            </Button>
          }
        >
          Filters changed — results show the previous selection.
        </Notice>
      )}
      {!presetsOpen && message}
      {shown && (
        <ScoreResults
          login={login}
          result={shown}
          processing={processing}
          stale={controls.stale}
          pending={controls.calculating}
          board={controls.tabs}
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
