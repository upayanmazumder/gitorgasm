'use client';

import type { ComponentProps, CSSProperties } from 'react';
import { CircleCheck, CircleX, Info, TriangleAlert } from 'lucide-react';
import { useTheme } from 'next-themes';
import { Toaster as SonnerToaster } from 'sonner';

type ToasterProps = ComponentProps<typeof SonnerToaster>;

const style = {
  '--normal-bg': 'var(--card)',
  '--normal-text': 'var(--foreground)',
  '--normal-border': 'var(--border-strong)',
  '--border-radius': 'var(--radius)',
  fontFamily: 'var(--typeface-text)',
} as CSSProperties;

const icons = {
  success: <CircleCheck className="size-4 text-success" />,
  error: <CircleX className="size-4 text-destructive" />,
  info: <Info className="size-4 text-info" />,
  warning: <TriangleAlert className="size-4 text-warning" />,
};

export function Toaster(props: ToasterProps) {
  const { theme = 'system' } = useTheme();
  return (
    <SonnerToaster
      theme={theme as ToasterProps['theme']}
      className="toaster group"
      icons={icons}
      style={style}
      {...props}
    />
  );
}
