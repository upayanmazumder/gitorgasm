'use client';

import { useState } from 'react';
import { ChevronDown, SlidersHorizontal } from 'lucide-react';

import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Field,
  FieldGroup,
  FieldLabel,
  Input,
  Switch,
} from '@/components/ui';

import { defaultForm } from '../form-query';
import { ContributorPicker, KindChips, RepositoryPicker } from '../pickers';
import { RulesEditor } from '../rules';
import type { ScoreFormValues } from '../types';
import { textField } from './form-fields';
import type { FormFieldsProps } from './types';

function hasExtras(form: ScoreFormValues): boolean {
  return (
    [form.search, form.rules].some(v => v.trim()) ||
    [form.repositories, form.users, form.kinds].some(v => v.length > 0) ||
    form.excludeBots !== defaultForm.excludeBots
  );
}

export function FilterFields({ login, form, set }: FormFieldsProps & { login: string }) {
  const extras = hasExtras(form);
  const [open, setOpen] = useState(extras);
  const [seen, setSeen] = useState(extras);
  // Loading a view with extra filters reveals them; the user can still close the section.
  if (extras !== seen) {
    setSeen(extras);
    if (extras) setOpen(true);
  }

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
            <Input id="score-search" {...textField({ form, set }, 'search')} />
          </Field>
          <Field>
            <RepositoryPicker
              login={login}
              value={form.repositories}
              onChange={value => set('repositories', value)}
            />
          </Field>
          <Field>
            <ContributorPicker
              login={login}
              value={form.users}
              onChange={value => set('users', value)}
            />
          </Field>
          <Field className="md:col-span-2">
            <KindChips value={form.kinds} onChange={value => set('kinds', value)} />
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
            <RulesEditor value={form.rules} onChange={value => set('rules', value)} />
          </Field>
        </FieldGroup>
      </CollapsibleContent>
    </Collapsible>
  );
}
