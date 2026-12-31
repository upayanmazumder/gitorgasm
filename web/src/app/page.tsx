import type { Metadata, Viewport } from 'next';

import { HomeView } from '@/components/home';
import { SITE_URL } from '@/lib/site';

const DESCRIPTION =
  'Transparent GitHub organization activity scoring across contributors, repositories, and teams. Inspect open score breakdowns or request a public report.';

export const viewport: Viewport = {
  themeColor: '#090909',
};

export const metadata: Metadata = {
  title: { absolute: 'GitHub Activity & Contributor Scoring | Gitorgasm' },
  description: DESCRIPTION,
  alternates: { canonical: '/' },
  openGraph: {
    url: '/',
    siteName: 'Gitorgasm',
    locale: 'en_US',
    title: 'Commit count lies, but Gitorgasm doesn’t.',
    description: DESCRIPTION,
    type: 'website',
  },
  twitter: {
    card: 'summary_large_image',
    title: 'Commit count lies, but Gitorgasm doesn’t.',
    description: DESCRIPTION,
  },
};

const JSON_LD = {
  '@context': 'https://schema.org',
  '@type': 'SoftwareApplication',
  name: 'Gitorgasm',
  url: SITE_URL,
  applicationCategory: 'DeveloperApplication',
  operatingSystem: 'Web',
  description: DESCRIPTION,
  offers: {
    '@type': 'Offer',
    price: '0',
    priceCurrency: 'USD',
  },
  featureList: [
    'Transparent GitHub contributor activity scores',
    'Repository daily UTC activity heatmaps',
    'GitHub team rollup comparisons',
    'Custom scoring weight rules and public org reports',
  ],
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
