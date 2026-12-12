'use client';

import { useState } from 'react';
import { ChevronDown, SlidersHorizontal } from 'lucide-react';

import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
  Input,
  Switch,
  Textarea,
} from '@/components/ui';

import { defaultForm } from '../form-query';
import type { ScoreFormValues } from '../types';
import { textField } from './form-fields';
import type { FormFieldsProps } from './types';

function hasExtras(form: ScoreFormValues): boolean {
  return (
    [form.search, form.repository, form.userId, form.kinds, form.rules].some(v => v.trim()) ||
    form.excludeBots !== defaultForm.excludeBots
  );
}

export function FilterFields({ form, set }: FormFieldsProps) {
  const extras = hasExtras(form);
  const [open, setOpen] = useState(extras);
  const [seen, setSeen] = useState(extras);
  // Loading a view with extra filters reveals them; the user can still close the section.
  if (extras !== seen) {
    setSeen(extras);
    if (extras) setOpen(true);
  }
  const text = (key: 'search' | 'repository' | 'userId' | 'kinds') => textField({ form, set }, key);

  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <CollapsibleTrigger
        render={<Button type="button" variant="ghost" className="group/more -ml-2" />}
      >
        <SlidersHorizontal aria-hidden="true" />
        More filters
        <ChevronDown
          aria-hidden="true"
          className="transition-transform group-data-panel-open/more:rotate-180 motion-reduce:transition-none"
        />
      </CollapsibleTrigger>
      <CollapsibleContent className="pt-4">
        <FieldGroup className="grid gap-4 md:grid-cols-2">
          <Field>
            <FieldLabel htmlFor="score-search">Only activity matching</FieldLabel>
            <Input id="score-search" {...text('search')} />
          </Field>
          <Field>
            <FieldLabel htmlFor="score-repository">Repository</FieldLabel>
            <Input id="score-repository" placeholder="acme/api" {...text('repository')} />
          </Field>
          <Field>
            <FieldLabel htmlFor="score-user">GitHub user ID</FieldLabel>
            <Input id="score-user" type="number" min="1" {...text('userId')} />
          </Field>
          <Field>
            <FieldLabel htmlFor="score-kinds">Event kinds</FieldLabel>
            <Input id="score-kinds" placeholder="commit, review" {...text('kinds')} />
            <FieldDescription>Separate kinds with commas.</FieldDescription>
          </Field>
          <Field orientation="horizontal">
            <Switch
              id="score-bots"
              checked={form.excludeBots}
              onCheckedChange={checked => set('excludeBots', checked)}
            />
            <FieldLabel htmlFor="score-bots">Hide bots</FieldLabel>
          </Field>
          <Field className="md:col-span-2">
            <FieldLabel htmlFor="score-rules">Scoring rules (JSON)</FieldLabel>
            <Textarea
              id="score-rules"
              value={form.rules}
              onChange={e => set('rules', e.target.value)}
              rows={6}
              className="font-mono text-sm"
            />
          </Field>
        </FieldGroup>
      </CollapsibleContent>
    </Collapsible>
  );
}
