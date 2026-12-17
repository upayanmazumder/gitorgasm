'use client';

import { useState } from 'react';
import { Braces } from 'lucide-react';

import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  FieldError,
  FieldLabel,
  Textarea,
} from '@/components/ui';

import { parseRules } from './rules-text';

interface Props {
  value: string;
  onApply: (text: string) => void;
}

// JSON stays available for sharing rules and for fields the editor doesn't show.
export function RulesJson({ value, onApply }: Props) {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState(value);
  const [error, setError] = useState<string | null>(null);
  const toggle = (next: boolean) => {
    if (next) setDraft(value);
    setError(null);
    setOpen(next);
  };
  const apply = () => {
    const parsed = parseRules(draft);
    setError(parsed.error);
    if (!parsed.error) onApply(draft.trim() ? draft : '');
  };
  return (
    <Collapsible open={open} onOpenChange={toggle}>
      <CollapsibleTrigger render={<Button type="button" variant="ghost" size="sm" />}>
        <Braces aria-hidden="true" />
        Import or export JSON
      </CollapsibleTrigger>
      <CollapsibleContent className="space-y-2 pt-2">
        <FieldLabel htmlFor="score-rules">Scoring rules (JSON)</FieldLabel>
        <Textarea
          id="score-rules"
          value={draft}
          onChange={event => setDraft(event.target.value)}
          rows={8}
          className="font-mono text-sm"
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? 'score-rules-error' : undefined}
        />
        {error && <FieldError id="score-rules-error">{error}</FieldError>}
        <div className="flex gap-2">
          <Button type="button" size="sm" onClick={apply}>
            Apply JSON
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void navigator.clipboard?.writeText(value)}
            disabled={!value}
          >
            Copy current rules
          </Button>
        </div>
      </CollapsibleContent>
    </Collapsible>
  );
}
