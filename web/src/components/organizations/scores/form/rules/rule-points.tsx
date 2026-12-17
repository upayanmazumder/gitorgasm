'use client';

import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui';

import { COUNT_LABELS } from '../../../analytics';
import { RuleNumber } from './rule-number';
import { pointsOf, quotaOf, RULE_KINDS, withPoints, withQuota, type Rules } from './rules-model';

interface Props {
  rules: Rules;
  onChange: (rules: Rules) => void;
}

export function RulePoints({ rules, onChange }: Props) {
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Event</TableHead>
          <TableHead>Points each</TableHead>
          <TableHead>Daily limit</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {RULE_KINDS.map(kind => (
          <TableRow key={kind}>
            <TableCell>{COUNT_LABELS[kind]}</TableCell>
            <TableCell>
              <RuleNumber
                id={`rule-points-${kind}`}
                label={`Points for each of ${COUNT_LABELS[kind]}`}
                value={pointsOf(rules, kind)}
                min={0}
                step={0.5}
                onCommit={points => onChange(withPoints(rules, { [kind]: points ?? 0 }))}
              />
            </TableCell>
            <TableCell>
              <RuleNumber
                id={`rule-quota-${kind}`}
                label={`Daily limit for ${COUNT_LABELS[kind]}`}
                value={quotaOf(rules, kind)}
                min={0}
                whole
                optional
                onCommit={limit => onChange(withQuota(rules, kind, limit))}
              />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
