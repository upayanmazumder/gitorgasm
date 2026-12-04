import { Notice, Working } from '@/components/common';

import type { Operation } from '../data';
import { countDone, hasProblems, summarize } from './result-copy';

interface Line {
  tone: 'info' | 'success' | 'error';
  text: string;
}

function lineOf(operation: Operation): Line {
  const summary = summarize(operation);
  switch (operation.status) {
    case 'queued':
      return { tone: 'info', text: 'Waiting to start.' };
    case 'planning':
      return { tone: 'info', text: 'Building the preview. Nothing has changed yet.' };
    case 'ready':
      return { tone: 'success', text: 'Preview ready. Nothing has changed yet.' };
    case 'running':
      return { tone: 'info', text: 'In progress. Gitorgasm makes one change at a time.' };
    case 'interrupted':
      return { tone: 'error', text: `Stopped before it finished. ${summary}.` };
    case 'completed':
      return hasProblems(operation)
        ? { tone: 'error', text: `Finished with problems. ${summary}.` }
        : { tone: 'success', text: `Finished. ${summary}.` };
  }
}

export function StatusLine({ operation }: { operation: Operation }) {
  const { tone, text } = lineOf(operation);
  if (operation.status === 'running') {
    return (
      <Working
        title={text}
        progress={{ done: countDone(operation), total: operation.results.length }}
      />
    );
  }
  return <Notice tone={tone}>{text}</Notice>;
}
