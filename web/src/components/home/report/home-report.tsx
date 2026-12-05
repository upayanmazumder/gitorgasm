'use client';

import { useRouter } from 'next/navigation';
import { toast } from 'sonner';

import { isApiError } from '@/api';
import { useRequestReport } from '@/components/organizations/public';
import { Button, Field, FieldError, FieldLabel, Input } from '@/components/ui';
import { useZodForm } from '@/hooks';
import { routes } from '@/lib/routes';

import { reportSchema } from './report-schema';
import styles from './report.module.css';

export function HomeReport() {
  const router = useRouter();
  const request = useRequestReport();
  const form = useZodForm(reportSchema, { defaultValues: { login: '' } });
  const error = form.formState.errors.login?.message;

  async function submit({ login }: { login: string }) {
    const open = () => router.push(routes.org(login).overview);
    try {
      await request.mutateAsync(login);
      open();
    } catch (cause) {
      const status = isApiError(cause) ? cause.status : undefined;
      const code = isApiError(cause) ? cause.code : undefined;
      if (status === 409 && code === 'organization_installed') open();
      else if (status === 429) {
        form.setError('login', { message: 'Too many report requests. Try again later.' });
      } else if (status === 503 && code === 'public_reports_disabled') {
        form.setError('login', { message: "Public reports aren't available right now." });
      } else toast.error('Could not request a report. Try again.');
    }
  }

  return (
    <section id="report" aria-labelledby="report-heading" className={styles.section}>
      <div className={styles.copy}>
        <h2 id="report-heading">Score any public organization</h2>
        <p>
          Enter a GitHub organization. We score its public activity from the last 30 days. Private
          repositories, members, and teams aren&apos;t included.
        </p>
      </div>
      <form onSubmit={form.handleSubmit(submit)} noValidate className={styles.panel}>
        <div className={styles.row}>
          <Field data-invalid={error ? true : undefined}>
            <FieldLabel htmlFor="report-login">GitHub organization</FieldLabel>
            <Input
              id="report-login"
              placeholder="vercel"
              autoComplete="off"
              {...form.register('login')}
              aria-invalid={error ? true : undefined}
              aria-describedby={error ? 'report-login-error' : undefined}
            />
            <FieldError id="report-login-error">{error}</FieldError>
          </Field>
          <Button type="submit" disabled={request.isPending} className="mt-6">
            {request.isPending ? 'Requesting…' : 'Get report'}
          </Button>
        </div>
      </form>
    </section>
  );
}
