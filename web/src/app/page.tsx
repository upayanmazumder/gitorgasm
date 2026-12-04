import type { Metadata } from 'next';

import { HomeView } from '@/components/home';

export const metadata: Metadata = {
  description: 'See who moves your GitHub organization forward.',
};

export default function Home() {
  return <HomeView />;
}
