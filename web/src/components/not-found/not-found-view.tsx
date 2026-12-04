import { MascotScene } from '@/components/mascot';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

export function NotFoundView() {
  return (
    <main
      id="main"
      className="mx-auto flex min-h-svh max-w-xl flex-col items-center justify-center gap-6 p-6 text-center"
    >
      <MascotScene pose="search" size={160} />
      <div className="space-y-2">
        <h1>We can’t find that page</h1>
        <p className="text-muted-foreground">It may have moved or never existed.</p>
      </div>
      <div className="flex flex-wrap justify-center gap-3">
        <LinkButton href={routes.organizations}>Go to dashboard</LinkButton>
        <LinkButton href={routes.home} variant="outline">
          Home
        </LinkButton>
      </div>
    </main>
  );
}
