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
        form.setError(
          'login',
          { message: 'Too many report requests. Try again later.' },
          { shouldFocus: true }
        );
      } else if (status === 503 && code === 'public_reports_disabled') {
        form.setError(
          'login',
          { message: "Public reports aren't available right now." },
          { shouldFocus: true }
        );
      } else toast.error('Could not request a report. Try again.');
    }
  }

  return (
    <section
      id="report"
      data-hide-pip="true"
      aria-labelledby="report-heading"
      className={styles.band}
    >
      {/* Restrained static sweeping tail contour tying the closing lookup back to the hero cat */}
      <svg aria-hidden="true" viewBox="0 0 360 180" className={styles.tailAccent} fill="none">
        <path
          d="M-20 175 C 70 170, 128 118, 178 72 C 218 36, 266 24, 304 44 C 330 58, 330 92, 304 102 C 282 110, 266 94, 274 76"
          stroke="currentColor"
          strokeWidth="12"
          strokeLinecap="round"
        />
      </svg>

      <div className={styles.inner}>
        <h2 id="report-heading" className={styles.heading}>
          What did your org ship?
        </h2>

        <form onSubmit={form.handleSubmit(submit)} noValidate className={styles.form}>
          <Field data-invalid={error ? true : undefined}>
            <FieldLabel htmlFor="report-login" className="sr-only">
              GitHub organization
            </FieldLabel>
            <div className={styles.urlBar}>
              <span aria-hidden="true" className={styles.urlPrefix}>
                github.com/
              </span>
              <Input
                id="report-login"
                placeholder="vercel…"
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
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

        <p className={styles.note}>
          30 days of public GitHub activity. No sign-in required. Private repositories and teams
          aren&apos;t included.
        </p>
      </div>
    </section>
  );
}
