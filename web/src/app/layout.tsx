import type { Metadata } from 'next';
import { Analytics } from '@vercel/analytics/next';
import { NuqsAdapter } from 'nuqs/adapters/next/app';

import './globals.css';

import { QueryProvider, SignInProvider, ThemeProvider } from '@/components/providers';
import { Toaster } from '@/components/ui';
import { TooltipProvider } from '@/components/ui/tooltip';
import { cn } from '@/lib';
import { fontVariables } from '@/styles';

export const metadata: Metadata = {
  title: { default: 'Gitorgasm', template: '%s · Gitorgasm' },
  description: 'See who moves your GitHub organization forward.',
};

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="en" suppressHydrationWarning className={cn('h-full', 'antialiased', fontVariables)}>
      {/* Browser extensions add attributes to body before hydration. The suppression covers only body's own attributes. */}
      <body suppressHydrationWarning className="min-h-svh bg-background">
        <ThemeProvider
          attribute="class"
          defaultTheme="system"
          enableSystem
          disableTransitionOnChange
        >
          <QueryProvider>
            <NuqsAdapter>
              <SignInProvider>
                <TooltipProvider delay={300}>{children}</TooltipProvider>
              </SignInProvider>
            </NuqsAdapter>
          </QueryProvider>
          <Toaster />
        </ThemeProvider>
        <Analytics />
      </body>
    </html>
  );
}
