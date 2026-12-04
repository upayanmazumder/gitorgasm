import type { Metadata } from 'next';

import { ScoresView } from '@/components/organizations/scores';

interface Props {
  params: Promise<{ login: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Scores · ${login}` };
}

export default async function Page({ params }: Props) {
  const { login } = await params;
  return <ScoresView login={login} />;
}
