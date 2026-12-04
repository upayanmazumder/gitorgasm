import {
  Field,
  FieldLabel,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui';

type Privacy = 'closed' | 'secret';

const PRIVACY: ReadonlyArray<{ value: Privacy; label: string }> = [
  { value: 'closed', label: 'Closed' },
  { value: 'secret', label: 'Secret' },
];

interface Props {
  value: Privacy | null;
  onChange: (privacy: Privacy) => void;
}

export function PrivacySelect({ value, onChange }: Props) {
  return (
    <Field className="max-w-xs">
      <FieldLabel htmlFor="people-team-privacy">Team privacy</FieldLabel>
      <Select items={PRIVACY} value={value} onValueChange={next => onChange(next as Privacy)}>
        <SelectTrigger id="people-team-privacy" className="w-full">
          <SelectValue placeholder="Choose privacy" />
        </SelectTrigger>
        <SelectContent>
          {PRIVACY.map(item => (
            <SelectItem key={item.value} value={item.value}>
              {item.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </Field>
  );
}
