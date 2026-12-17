'use client';

import { Card, CardContent } from '@/components/ui';

import { ActivityField, DateRangeField, FilterFields, PeriodField } from './fields';
import type { ScoreFormValues as Form } from './types';

interface Props {
  login: string;
  form: Form;
  onChange: (form: Form) => void;
  pending: boolean;
}

// Filters apply on their own; there is nothing to submit.
export function ScoreFilters({ login, form, onChange, pending }: Props) {
  const set = <K extends keyof Form>(key: K, value: Form[K]) => onChange({ ...form, [key]: value });

  return (
    <Card>
      <CardContent>
        <form
          onSubmit={event => event.preventDefault()}
          aria-label="Score filters"
          aria-busy={pending}
          className="space-y-4"
        >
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
          </div>
          <FilterFields login={login} form={form} set={set} />
        </form>
      </CardContent>
    </Card>
  );
}
