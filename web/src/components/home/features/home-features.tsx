import { BarChart3, Plug, Trophy } from 'lucide-react';

import { Card, CardDescription, CardHeader, CardTitle } from '@/components/ui';

import styles from './features.module.css';

const features = [
  {
    icon: Plug,
    title: 'Connect your organization',
    description: 'Install the GitHub App, and Gitorgasm starts collecting activity.',
  },
  {
    icon: BarChart3,
    title: 'See the activity',
    description: 'Commits, pull requests, reviews, and issues for any period.',
  },
  {
    icon: Trophy,
    title: 'Rank and export',
    description: 'Rank contributors, repositories, and teams, then export a CSV.',
  },
];

export function HomeFeatures() {
  return (
    <section id="how-it-works" aria-labelledby="workflow-heading" className={styles.section}>
      <h2 id="workflow-heading">How it works</h2>
      <p className={styles.intro}>Three steps from a GitHub organization to clear scores.</p>
      <ol className={styles.cards} role="list">
        {features.map(({ icon: Icon, title, description }) => (
          <li key={title}>
            <Card className="h-full">
              <CardHeader>
                <span className="mb-2 flex size-10 items-center justify-center rounded-xl bg-primary text-primary-foreground">
                  <Icon aria-hidden="true" className="size-5" />
                </span>
                <CardTitle>
                  <h3>{title}</h3>
                </CardTitle>
                <CardDescription className="text-base">{description}</CardDescription>
              </CardHeader>
            </Card>
          </li>
        ))}
      </ol>
    </section>
  );
}
