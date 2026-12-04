'use client';

import { isApiError } from '@/api';
import { PageHeader, PageShell } from '@/components/layout';
import { Button, LinkButton, StatusMessage } from '@/components/ui';

import { ReadError } from '../feedback';
import { OrganizationNav } from '../navigation';
import { ProcessingNotice, processingProgress } from '../sync';
import { ScoreForm } from './form';
import { PresetsPanel } from './presets';
import { ScoreResults } from './results';
import { errorMessage, useScoreControls } from './state';

interface Props {
  login: string;
}

export function ScoresView({ login }: Props) {
  const controls = useScoreControls(login);
  const { daily, presets, calculate, savePreset, removePreset, activatePreset, shown, owner } =
    controls;
  const sync = controls.sync;
  // A failed status read must not leave stale queue state on screen.
  const processing = processingProgress(sync.isError ? undefined : sync.data);
  const notReady =
    daily.isError && isApiError(daily.error) && daily.error.code === 'scores_pending';
  const provisional = daily.data?.provisional === true;
  return (
    <PageShell width="wide">
      <div className="space-y-6">
        <PageHeader
          lead={
            <LinkButton href="/organizations" variant="link">
              Organizations
            </LinkButton>
          }
          title={`${login} scores`}
        />
        <OrganizationNav login={login} current="scores" />
      </div>
      {daily.isPending && <StatusMessage role="status">Loading scores…</StatusMessage>}
      {daily.isError &&
        (notReady && processing ? (
          <div className="space-y-4">
            <ProcessingNotice
              progress={processing}
              subject="scores"
              published={false}
              login={login}
            />
            <Button
              variant="outline"
              disabled={daily.isFetching || sync.isFetching}
              onClick={() => {
                void daily.refetch();
                void sync.refetch();
              }}
            >
              Check progress again
            </Button>
          </div>
        ) : (
          <ReadError
            error={daily.error}
            subject="scores"
            org={login}
            retrying={daily.isFetching}
            onRetry={() => {
              void daily.refetch();
              if (notReady) void sync.refetch();
            }}
          />
        ))}
      {provisional && (
        <p className="text-sm text-muted-foreground">Custom scores need a final score snapshot.</p>
      )}
      <ScoreForm
        form={controls.form}
        onChange={controls.setForm}
        onSubmit={controls.submit}
        disabled={!shown || provisional}
        pending={calculate.isPending}
      />
      {presets.isPending && <StatusMessage role="status">Loading presets…</StatusMessage>}
      {presets.isError && (
        <ReadError
          error={presets.error}
          subject="saved presets"
          org={login}
          retrying={presets.isFetching}
          onRetry={() => void presets.refetch()}
          retryLabel="Retry presets"
        />
      )}
      {owner.isError && (
        <div className="space-y-4">
          <StatusMessage role="status">
            Could not verify owner access. You can still apply and export scoring options.
          </StatusMessage>
          <Button
            variant="outline"
            onClick={() => void owner.refetch()}
            disabled={owner.isFetching}
          >
            Check owner access
          </Button>
        </div>
      )}
      <PresetsPanel
        presets={presets.data ?? []}
        name={controls.presetName}
        onNameChange={controls.setPresetName}
        onLoad={controls.load}
        onSave={controls.save}
        onRemove={controls.remove}
        onActivate={controls.activate}
        onImport={controls.importQuery}
        onExport={controls.exportQuery}
        onError={controls.setMessage}
        canManage={owner.data === true && !owner.isError}
        busy={savePreset.isPending || removePreset.isPending || activatePreset.isPending}
      />
      {controls.message && <StatusMessage role="status">{controls.message}</StatusMessage>}
      {calculate.isError && (
        <StatusMessage role="alert" tone="error">
          {errorMessage(
            calculate.error,
            'Could not calculate scores. Choose Show scores to retry.'
          )}
        </StatusMessage>
      )}
      {controls.exportError && (
        <StatusMessage role="alert" tone="error">
          {controls.exportError}
        </StatusMessage>
      )}
      {shown && (
        <ScoreResults
          login={login}
          result={shown}
          processing={processing}
          stale={controls.stale}
          pending={calculate.isPending}
          exporting={controls.exporting}
          exportBlocked={provisional}
          onExport={view => void controls.exportCsv(view)}
          onReset={controls.reset}
        />
      )}
    </PageShell>
  );
}
