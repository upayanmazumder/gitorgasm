import { AnalyticsView } from '@/components/organizations/analytics';

export default async function AnalyticsPage({ params }: { params: Promise<{ login: string }> }) {
  const { login } = await params;
  return <AnalyticsView login={login} />;
}
