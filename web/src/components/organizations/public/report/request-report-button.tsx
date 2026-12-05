'use client';

import type { ReactNode } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';

import { isApiError } from '@/api';
import { Button } from '@/components/ui';

import { publicKeys, useRequestReport } from '../data';

interface Props {
  login: string;
  children: ReactNode;
  variant?: 'default' | 'outline';
}

export function RequestReportButton({ login, children, variant = 'default' }: Props) {
  const client = useQueryClient();
  const request = useRequestReport();

  async function onClick() {
    try {
      const report = await request.mutateAsync(login);
      if (report.status === 'ready') toast.success('The report is up to date.');
      else await client.invalidateQueries({ queryKey: publicKeys.detail(login) });
    } catch (error) {
      toast.error(
        isApiError(error) && error.status === 429
          ? 'Too many report requests. Try again later.'
          : 'Could not request a report. Try again.'
      );
    }
  }

  return (
    <Button variant={variant} disabled={request.isPending} onClick={() => void onClick()}>
      {children}
    </Button>
  );
}
