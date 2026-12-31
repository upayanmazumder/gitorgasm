'use client';

import { Monitor, Moon, Sun } from 'lucide-react';
import { useTheme } from 'next-themes';

import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useMounted } from '@/hooks';

const NEXT = { light: 'dark', dark: 'system', system: 'light' } as const;
const LABEL = { light: 'Light', dark: 'Dark', system: 'System' } as const;
const ICON = { light: Sun, dark: Moon, system: Monitor };

type Theme = keyof typeof NEXT;

export function ThemeToggle() {
  const mounted = useMounted();
  const { theme, setTheme } = useTheme();
  const current: Theme = mounted && theme && theme in NEXT ? (theme as Theme) : 'system';
  const Icon = ICON[current];

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={`Theme: ${current}. Change theme`}
            onClick={() => setTheme(NEXT[current])}
          />
        }
      >
        <Icon aria-hidden="true" />
      </TooltipTrigger>
      <TooltipContent>Theme: {LABEL[current]}</TooltipContent>
    </Tooltip>
  );
}
