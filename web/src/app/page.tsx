import type { Metadata } from 'next';

import { HomeView } from '@/components/home';

const DESCRIPTION =
  'Transparent GitHub organization activity scoring across contributors, repositories, and teams. Inspect score breakdowns or request a public report.';

export const metadata: Metadata = {
  title: 'GitHub Organization Activity & Contributor Scores | Gitorgasm',
  description: DESCRIPTION,
  openGraph: {
    title: 'Gitorgasm — Commits lie. Real work doesn’t.',
    description: DESCRIPTION,
    type: 'website',
  },
  twitter: {
    card: 'summary_large_image',
    title: 'Gitorgasm — Commits lie. Real work doesn’t.',
    description: DESCRIPTION,
  },
};

const JSON_LD = {
  '@context': 'https://schema.org',
  '@type': 'SoftwareApplication',
  name: 'Gitorgasm',
  applicationCategory: 'DeveloperApplication',
  operatingSystem: 'Web',
  description: DESCRIPTION,
};

export default function Home() {
  return (
    <>
      <script
        type="application/ld+json"
        dangerouslySetInnerHTML={{ __html: JSON.stringify(JSON_LD) }}
      />
      <HomeView />
    </>
  );
}
