'use client';

import type { UseQueryResult } from '@tanstack/react-query';

import { readFailure } from '@/api';
import { Notice, Timestamp } from '@/components/common';
import { celebrate, MascotScene } from '@/components/mascot';
import { Button, LinkButton } from '@/components/ui';
import { useBecame } from '@/hooks/use-became';
import { routes } from '@/lib/routes';

import type { Operation } from '../data';
import { describeRequest } from '../draft';
import { PlanControls } from './plan-controls';
import { StatusLine } from './progress-status';
import { ReceiptDetails } from './receipt-details';
import { hasProblems, summarize } from './result-copy';
import { ResultGroups } from './result-groups';
import { ResultNotes } from './result-notes';

interface Props {
  login: string;
  query: UseQueryResult<Operation>;
  operation: Operation;
  reviewAgainHelp: string | null;
  onReviewAgain: (operation: Operation) => void;
  onOpen: (id: string) => void;
  onCheckRecent: () => void;
}

function applied(operation: Operation) {
  return (
    operation.mode === 'execute' && operation.status === 'completed' && !hasProblems(operation)
  );
}

export function OperationBody({ login, query, operation, reviewAgainHelp, ...actions }: Props) {
  const failure = query.isError ? readFailure(query.error, 'the progress', login) : null;
  const done = applied(operation);
  useBecame(done, () => celebrate('Changes applied', summarize(operation)));
  const described = {
    kind: operation.kind,
    count: operation.target_count,
    role: operation.role,
    teamName: operation.team_slug ?? operation.results[0]?.target_ref ?? null,
  };

  return (
    <div className="space-y-6">
      {done && (
        <div className="flex justify-center">
          <MascotScene pose="celebrate" size={96} />
        </div>
      )}
      <div className="space-y-1">
        <p className="font-semibold">{describeRequest(described, login)}</p>
        <p className="text-sm text-muted-foreground">
          Sent <Timestamp value={operation.created_at} />
          {operation.completed_at && (
            <>
              . Finished <Timestamp value={operation.completed_at} />
            </>
          )}
        </p>
      </div>
      {failure && (
        <Notice
          tone="warning"
          action={
            failure.signIn ? (
              <LinkButton href={routes.auth.login} native size="sm">
                Sign in again
              </LinkButton>
            ) : (
              <Button
                variant="outline"
                size="sm"
                onClick={() => void query.refetch()}
                disabled={query.isFetching}
              >
                Check progress
              </Button>
            )
          }
        >
          {failure.generic ? "Couldn't refresh the progress." : failure.message} Showing the last
          update.
        </Notice>
      )}
      <StatusLine operation={operation} />
      <ReceiptDetails operation={operation} onOpen={actions.onOpen} />
      <ResultNotes
        operation={operation}
        org={login}
        reviewAgainHelp={reviewAgainHelp}
        onReviewAgain={() => actions.onReviewAgain(operation)}
      />
      <ResultGroups operation={operation} />
      <PlanControls
        key={operation.id}
        login={login}
        operation={operation}
        onOpen={actions.onOpen}
        onCheckRecent={actions.onCheckRecent}
      />
    </div>
  );
}
