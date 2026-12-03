'use client';

import { PageHeader, PageShell } from '@/components/layout';
import { Button, LinkButton, StatusMessage } from '@/components/ui';

import { ReadError } from '../feedback';
import { OrganizationNav } from '../navigation';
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
      {daily.isError && (
        <ReadError
          error={daily.error}
          subject="scores"
          org={login}
          retrying={daily.isFetching}
          onRetry={() => void daily.refetch()}
        />
      )}
      <ScoreForm
        form={controls.form}
        onChange={controls.setForm}
        onSubmit={controls.submit}
        disabled={!shown}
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
          stale={controls.stale}
          pending={calculate.isPending}
          exporting={controls.exporting}
          onExport={view => void controls.exportCsv(view)}
          onReset={controls.reset}
        />
      )}
    </PageShell>
  );
}
