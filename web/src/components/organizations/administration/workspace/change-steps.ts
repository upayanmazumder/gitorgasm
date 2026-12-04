import type { Operation } from '../data';
import type { Phase } from '../draft';

export type ChangeStep = 'setup' | 'review' | 'confirm' | 'progress';

export const CHANGE_STEPS: readonly ChangeStep[] = ['setup', 'review', 'confirm', 'progress'];

export const STEP_LABELS: Record<ChangeStep, string> = {
  setup: 'Set up',
  review: 'Check',
  confirm: 'Confirm',
  progress: 'Done',
};

export const STEP_HINTS: Record<ChangeStep, string> = {
  setup: 'Pick an action and who it applies to.',
  review: 'Check the change, then create a preview. Nothing changes on GitHub yet.',
  confirm: 'Check the preview, then apply the changes.',
  progress: 'See what changed on GitHub.',
};

export function currentStep(
  phase: Phase,
  receipt: string | null,
  operation: Operation | undefined
): ChangeStep {
  if (receipt) return operation?.mode === 'execute' ? 'progress' : 'confirm';
  return phase.name === 'editing' ? 'setup' : 'review';
}
