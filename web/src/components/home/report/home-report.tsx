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
    <section id="report" aria-labelledby="report-heading" className={styles.band}>
      <div className={styles.inner}>
        <div className={styles.copy}>
          <h2 id="report-heading" className={styles.heading}>
            Score any public organization.
          </h2>
          <p className={styles.lead}>
            Type a GitHub org to see its last 30 days of public activity without signing in. Private
            repos and teams stay private.
          </p>
        </div>

        <form onSubmit={form.handleSubmit(submit)} noValidate className={styles.form}>
          <Field data-invalid={error ? true : undefined}>
            <FieldLabel htmlFor="report-login" className={styles.label}>
              GitHub organization
            </FieldLabel>
            <div className={styles.inputRow}>
              <Input
                id="report-login"
                placeholder="vercel"
                autoComplete="off"
                className={styles.input}
                {...form.register('login')}
                aria-invalid={error ? true : undefined}
                aria-describedby={error ? 'report-login-error' : undefined}
              />
              <Button type="submit" disabled={request.isPending} className={styles.submit}>
                {request.isPending ? 'Requesting…' : 'Get report'}
              </Button>
            </div>
            <FieldError id="report-login-error" className={styles.error}>
              {error}
            </FieldError>
          </Field>
        </form>
      </div>
    </section>
  );
}
