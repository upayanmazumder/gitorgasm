import { useState, type ChangeEvent } from 'react';
import * as z from 'zod';

import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui';
import { useZodForm } from '@/hooks';

import {
  MAX_IMPORT_BYTES,
  mergePeople,
  parsePasted,
  readImportFile,
  type ImportResult,
  type Person,
} from '../draft';
import { ImportReport } from './import-report';
import { PasteForm, UploadField } from './import-sources';
import type { ImportOutcome, ImportSource } from './types';

const pasteSchema = z.object({
  text: z
    .string()
    .refine(
      text => new TextEncoder().encode(text).length <= MAX_IMPORT_BYTES,
      'Paste at most 64 KiB of text.'
    ),
});

interface Props {
  people: readonly Person[];
  max: number;
  onChange: (people: Person[]) => void;
}

export function ImportPeople({ people, max, onChange }: Props) {
  const [report, setReport] = useState<{ source: ImportSource; outcome: ImportOutcome } | null>(
    null
  );
  const form = useZodForm(pasteSchema, { defaultValues: { text: '' } });

  // Returns true when the people were added, so the caller can clear what it consumed.
  function apply(source: ImportSource, result: ImportResult) {
    if (!result.ok) {
      setReport({ source, outcome: { error: result.error, row: result.row } });
      return false;
    }
    const incoming = result.logins.map(login => ({ login, id: null, member: false }));
    const merged = mergePeople(people, incoming, max);
    if (!merged.overflow) onChange(merged.people);
    setReport({ source, outcome: { ...merged, invalid: result.invalid } });
    return !merged.overflow;
  }

  function addPasted({ text }: { text: string }) {
    const result = parsePasted(text);
    // Only invalid tokens stay, so the user can fix them in place.
    if (apply({ kind: 'paste' }, result) && result.ok) {
      form.reset({ text: result.invalid.map(issue => issue.value).join('\n') });
    }
  }

  async function addFile(event: ChangeEvent<HTMLInputElement>) {
    const input = event.currentTarget;
    const file = input.files?.[0];
    if (!file) return;
    apply({ kind: 'file', name: file.name }, await readImportFile(file));
    // Clearing the input lets the same file be chosen again.
    input.value = '';
  }

  return (
    <div className="space-y-4">
      <h4>Paste or upload usernames</h4>
      <Tabs defaultValue="paste">
        <TabsList>
          <TabsTrigger value="paste">Paste</TabsTrigger>
          <TabsTrigger value="upload">Upload</TabsTrigger>
        </TabsList>
        <TabsContent value="paste" className="pt-2">
          <PasteForm form={form} onSubmit={addPasted} />
        </TabsContent>
        <TabsContent value="upload" className="pt-2">
          <UploadField onChange={event => void addFile(event)} />
        </TabsContent>
      </Tabs>
      {report && <ImportReport source={report.source} outcome={report.outcome} max={max} />}
    </div>
  );
}
