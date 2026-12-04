'use client';

import { ChevronDown, Ellipsis } from 'lucide-react';

import { CopyButton, StatusBadge } from '@/components/common';
import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui';

import type { Preset } from '../data';

// The server refuses to change or delete the built-in view.
export const PROTECTED_PRESET = 'Default';

interface Props {
  preset: Preset;
  canManage: boolean;
  busy: boolean;
  onLoad: (preset: Preset) => void;
  onActivate: (name: string) => void;
  onDelete: (name: string) => void;
}

export function PresetRow({ preset, canManage, busy, onLoad, onActivate, onDelete }: Props) {
  const json = JSON.stringify(preset.query, null, 2);
  return (
    <li className="space-y-2 py-3">
      <div className="flex items-center gap-2">
        <span className="min-w-0 flex-1 font-medium wrap-anywhere">{preset.name}</span>
        {preset.is_active && <StatusBadge tone="success">Active</StatusBadge>}
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button variant="ghost" size="icon-sm" aria-label={`Actions for ${preset.name}`} />
            }
          >
            <Ellipsis aria-hidden="true" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem onClick={() => onLoad(preset)}>Load</DropdownMenuItem>
            {canManage && (
              <>
                <DropdownMenuItem
                  disabled={busy || preset.is_active}
                  onClick={() => onActivate(preset.name)}
                >
                  Make active
                </DropdownMenuItem>
                <DropdownMenuItem
                  variant="destructive"
                  disabled={busy || preset.is_active || preset.name === PROTECTED_PRESET}
                  onClick={() => onDelete(preset.name)}
                >
                  Delete
                </DropdownMenuItem>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <Collapsible>
        <CollapsibleTrigger
          render={
            <Button
              variant="link"
              size="sm"
              className="group/json h-auto px-0"
              aria-label={`Show saved filters as JSON for ${preset.name}`}
            />
          }
        >
          Show saved filters as JSON
          <ChevronDown
            aria-hidden="true"
            className="transition-transform group-data-panel-open/json:rotate-180 motion-reduce:transition-none"
          />
        </CollapsibleTrigger>
        <CollapsibleContent className="relative mt-2">
          <pre className="overflow-x-auto rounded-lg bg-muted p-3 pr-10 font-mono text-sm break-all whitespace-pre-wrap">
            {json}
          </pre>
          <div className="absolute top-1 right-1">
            <CopyButton value={json} label={`Copy JSON for ${preset.name}`} />
          </div>
        </CollapsibleContent>
      </Collapsible>
    </li>
  );
}
