import type { ChangeEvent } from 'react';
import type { UseFormReturn } from 'react-hook-form';

import {
  Button,
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
  Input,
  Textarea,
} from '@/components/ui';

interface PasteValues {
  text: string;
}

interface PasteProps {
  form: UseFormReturn<PasteValues, unknown, PasteValues>;
  onSubmit: (values: PasteValues) => void;
}

export function PasteForm({ form, onSubmit }: PasteProps) {
  const error = form.formState.errors.text?.message;
  return (
    <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-3">
      <Field data-invalid={error ? true : undefined}>
        <FieldLabel htmlFor="people-paste">Usernames</FieldLabel>
        <Textarea
          id="people-paste"
          rows={5}
          {...form.register('text')}
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? 'people-paste-error' : 'people-paste-help'}
        />
        <FieldError id="people-paste-error">{error}</FieldError>
        <FieldDescription id="people-paste-help">
          Separate usernames with spaces, commas, or new lines. A leading @ is fine.
        </FieldDescription>
      </Field>
      <Button type="submit" variant="outline">
        Add usernames
      </Button>
    </form>
  );
}

export function UploadField({
  onChange,
}: {
  onChange: (event: ChangeEvent<HTMLInputElement>) => void;
}) {
  return (
    <Field>
      <FieldLabel htmlFor="people-file">CSV or JSON file</FieldLabel>
      <Input
        id="people-file"
        type="file"
        accept=".csv,.json,text/csv,application/json"
        aria-describedby="people-file-help"
        onChange={onChange}
      />
      <FieldDescription id="people-file-help">
        Up to 64 KiB of UTF-8 text. A CSV needs a login, username, github_username, or github
        column, or one username per row. A JSON file needs a list of usernames, or objects with one
        of those fields.
      </FieldDescription>
    </Field>
  );
}
