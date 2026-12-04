'use client';

import type { FormEvent } from 'react';

import { Button, Card, CardContent } from '@/components/ui';

import { ActivityField, DateRangeField, FilterFields, PeriodField } from './fields';
import type { ScoreFormValues as Form } from './types';

interface Props {
  form: Form;
  onChange: (form: Form) => void;
  onSubmit: () => void;
  disabled: boolean;
  pending: boolean;
}

export function ScoreFilters({ form, onChange, onSubmit, disabled, pending }: Props) {
  const set = <K extends keyof Form>(key: K, value: Form[K]) => onChange({ ...form, [key]: value });

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    onSubmit();
  }

  return (
    <Card>
      <CardContent>
        <form onSubmit={submit} aria-label="Score filters" className="space-y-4">
          <div className="flex flex-wrap items-start gap-3">
            <PeriodField value={form.period} onChange={period => set('period', period)} />
            <ActivityField value={form.category} onChange={category => set('category', category)} />
            {form.period === 'custom' && (
              <DateRangeField
                start={form.start}
                end={form.end}
                onChange={(start, end) => onChange({ ...form, start, end })}
              />
            )}
            <Button type="submit" disabled={disabled || pending} className="self-end">
              {pending ? 'Calculating…' : 'Show scores'}
            </Button>
          </div>
          <FilterFields form={form} set={set} />
        </form>
      </CardContent>
    </Card>
  );
}
