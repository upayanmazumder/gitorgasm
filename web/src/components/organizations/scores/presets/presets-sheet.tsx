'use client';

import { useState, type ReactNode } from 'react';

import {
  ScrollArea,
  Separator,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui';

import type { Preset } from '../data';
import { DeletePresetDialog } from './delete-preset-dialog';
import { PresetRow } from './preset-row';
import { QueryTransfer } from './query-transfer';
import { SavePresetForm } from './save-preset-form';

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  presets: Preset[];
  // Loading, read-error, and action feedback rendered above the list.
  feedback?: ReactNode;
  name: string;
  onNameChange: (name: string) => void;
  onLoad: (preset: Preset) => void;
  onSave: () => void;
  onRemove: (name: string) => void;
  onActivate: (name: string) => void;
  onImport: (text: string) => void;
  onExport: () => void;
  onError: (message: string) => void;
  canManage: boolean;
  busy: boolean;
}

export function PresetsSheet(props: Props) {
  const { open, onOpenChange, presets, feedback, canManage, busy } = props;
  const [deleting, setDeleting] = useState<string | null>(null);
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="right" className="w-full sm:max-w-md">
        <SheetHeader>
          <SheetTitle>Saved views</SheetTitle>
          <SheetDescription>
            Load a saved view into the filters. The active view&apos;s scoring rules apply to
            everyone.
          </SheetDescription>
        </SheetHeader>
        <ScrollArea className="min-h-0 flex-1">
          <div className="space-y-6 px-6 pb-6">
            {feedback}
            <ul aria-label="Saved views" className="divide-y">
              {presets.map(preset => (
                <PresetRow
                  key={preset.name}
                  preset={preset}
                  canManage={canManage}
                  busy={busy}
                  onLoad={props.onLoad}
                  onActivate={props.onActivate}
                  onDelete={setDeleting}
                />
              ))}
            </ul>
            {canManage && (
              <SavePresetForm
                name={props.name}
                busy={busy}
                onNameChange={props.onNameChange}
                onSave={props.onSave}
              />
            )}
            <Separator />
            <QueryTransfer
              onImport={props.onImport}
              onExport={props.onExport}
              onError={props.onError}
            />
          </div>
        </ScrollArea>
        <DeletePresetDialog
          name={deleting}
          onCancel={() => setDeleting(null)}
          onConfirm={props.onRemove}
        />
      </SheetContent>
    </Sheet>
  );
}
