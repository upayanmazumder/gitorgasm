import { Button, Field, Input } from '@/components/ui';

import { MAX_QUERY_BYTES } from '../data';

interface Props {
  onImport: (text: string) => void;
  onExport: () => void;
  onError: (message: string) => void;
}

export function QueryTransfer({ onImport, onExport, onError }: Props) {
  return (
    <div className="space-y-4 border-t border-border pt-4">
      <p className="text-muted-foreground">
        Import or export complete scoring options, including dates, filters, and custom rules. JSON
        only, up to 16 KiB. No scores or credentials are included.
      </p>
      <Field label="Import scoring options (JSON)">
        <Input
          type="file"
          accept=".json,application/json"
          onChange={event => {
            const file = event.target.files?.[0];
            event.target.value = '';
            if (!file) return;
            if (file.size > MAX_QUERY_BYTES) {
              onError('Scoring options must be no larger than 16 KiB.');
              return;
            }
            void file
              .text()
              .then(onImport)
              .catch(() => onError('Could not read the scoring options file.'));
          }}
        />
      </Field>
      <Button type="button" variant="outline" onClick={onExport}>
        Export scoring options
      </Button>
    </div>
  );
}
