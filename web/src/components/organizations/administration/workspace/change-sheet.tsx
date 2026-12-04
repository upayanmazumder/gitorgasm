'use client';

import {
  ScrollArea,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui';

import type { Capability } from '../data';
import { ChangeStepContent } from './change-step-content';
import { ChangeStepper } from './change-stepper';
import { currentStep, STEP_HINTS } from './change-steps';
import type { PeopleWorkspaceState } from './use-people-workspace';

interface Props {
  login: string;
  capability: Capability;
  workspace: PeopleWorkspaceState;
}

export function ChangeSheet({ login, capability, workspace }: Props) {
  const { state, receipt, operation } = workspace;
  const step = currentStep(state.phase, receipt, operation.data);
  return (
    <Sheet open={workspace.open} onOpenChange={workspace.setOpen}>
      {/* Registered focus targets inside the sheet decide where focus goes, not the dialog. */}
      <SheetContent
        side="right"
        initialFocus={false}
        className="gap-0 data-[side=right]:w-full data-[side=right]:sm:max-w-2xl"
      >
        <SheetHeader className="gap-4 border-b pr-14">
          <div className="space-y-1">
            <SheetTitle className="text-lg font-semibold">
              {receipt === null ? 'New change' : 'Request'}
            </SheetTitle>
            <SheetDescription>{STEP_HINTS[step]}</SheetDescription>
          </div>
          <ChangeStepper current={step} />
        </SheetHeader>
        <ScrollArea className="min-h-0 flex-1">
          <div className="p-6">
            <ChangeStepContent login={login} capability={capability} workspace={workspace} />
          </div>
        </ScrollArea>
      </SheetContent>
    </Sheet>
  );
}
