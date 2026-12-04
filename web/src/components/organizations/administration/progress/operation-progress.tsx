'use client';

import type { UseQueryResult } from '@tanstack/react-query';

import { isApiError } from '@/api';
import { Notice } from '@/components/common';
import { Button } from '@/components/ui';

import { ReadError } from '../../feedback';
import { isReceiptId, type Operation } from '../data';
import { OperationBody } from './operation-body';

interface Props {
  login: string;
  receipt: string;
  query: UseQueryResult<Operation>;
  // Why "Review again" is unavailable, or null when it is available.
  reviewAgainHelp: string | null;
  onReviewAgain: (operation: Operation) => void;
  onClose: () => void;
  onOpen: (id: string) => void;
  onCheckRecent: () => void;
  register: (target: string) => (element: HTMLElement | null) => void;
}

function Content({ login, query, ...body }: Omit<Props, 'receipt' | 'onClose' | 'register'>) {
  const { data, error } = query;
  if (data) return <OperationBody login={login} query={query} operation={data} {...body} />;
  if (query.isPending) return <Notice>Loading the request…</Notice>;
  if (isApiError(error) && error.status === 404) {
    return (
      <Notice tone="error">We can&apos;t find this request for your account in {login}.</Notice>
    );
  }
  return (
    <ReadError
      error={error}
      subject="the request"
      org={login}
      retrying={query.isFetching}
      onRetry={() => void query.refetch()}
      retryLabel="Check progress"
    />
  );
}

export function OperationProgress({ receipt, onClose, register, ...body }: Props) {
  return (
    <section aria-labelledby="people-progress-heading" className="space-y-6">
      <h3 id="people-progress-heading" tabIndex={-1} ref={register('progress')}>
        Request progress
      </h3>
      {isReceiptId(receipt) ? (
        <Content {...body} />
      ) : (
        <Notice tone="error">This request link is not valid.</Notice>
      )}
      <Button variant="outline" onClick={onClose}>
        Close request
      </Button>
    </section>
  );
}
