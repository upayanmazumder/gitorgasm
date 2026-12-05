import { EmptyState, ErrorState, Working } from '@/components/common';

import type { PublicOrganization } from '../data';
import { RequestReportButton } from './request-report-button';

interface Props {
  login: string;
  organization: PublicOrganization;
}

// Shown in place of data, so only states without data reach it.
export function ReportState({ login, organization }: Props) {
  const status = organization.report?.status;

  if (status === 'queued' || status === 'collecting') {
    return <Working title="Collecting public activity…" />;
  }
  if (status === 'failed') {
    const missing = organization.report?.error_code === 'organization_not_found';
    return (
      <ErrorState
        title={
          missing
            ? `We couldn't find a public GitHub organization named ${login}.`
            : 'Could not build the report. Try again.'
        }
        action={<RequestReportButton login={login}>Try again</RequestReportButton>}
      />
    );
  }
  if (organization.source === 'installation') {
    return (
      <EmptyState
        pose="sleep"
        title="No public activity yet"
        description="Public repositories of this organization have no scored activity yet."
      />
    );
  }
  return (
    <EmptyState
      pose="sleep"
      title="No public report yet"
      description={
        organization.reports_enabled
          ? 'Build one from public GitHub data. It usually takes a few minutes.'
          : "Public reports aren't available on this server."
      }
      action={
        organization.reports_enabled && (
          <RequestReportButton login={login}>Build a report</RequestReportButton>
        )
      }
    />
  );
}
