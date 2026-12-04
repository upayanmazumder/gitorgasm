'use client';

import { useRef } from 'react';
import { Download, Upload } from 'lucide-react';

import { Button } from '@/components/ui';

import { MAX_QUERY_BYTES } from '../data';

interface Props {
  onImport: (text: string) => void;
  onExport: () => void;
  onError: (message: string) => void;
}

export function QueryTransfer({ onImport, onExport, onError }: Props) {
  const input = useRef<HTMLInputElement>(null);
  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground">
        Move filters and scoring rules as a JSON file, up to 16 KiB. No scores or credentials are
        included.
      </p>
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={() => input.current?.click()}>
          <Upload aria-hidden="true" />
          Import JSON
        </Button>
        <Button type="button" variant="outline" onClick={onExport}>
          <Download aria-hidden="true" />
          Export JSON
        </Button>
      </div>
      <input
        ref={input}
        type="file"
        accept=".json,application/json"
        aria-label="JSON file to import"
        tabIndex={-1}
        className="sr-only"
        onChange={event => {
          const file = event.target.files?.[0];
          event.target.value = '';
          if (!file) return;
          if (file.size > MAX_QUERY_BYTES) {
            onError('The file must be 16 KiB or smaller.');
            return;
          }
          void file
            .text()
            .then(onImport)
            .catch(() => onError("We couldn't read that file."));
        }}
      />
    </div>
  );
}
