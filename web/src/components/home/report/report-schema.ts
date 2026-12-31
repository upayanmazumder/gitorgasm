import * as z from 'zod';

const PREFIX = /^(?:https?:\/\/)?(?:www\.)?github\.com\//i;

// Accepts plain logins, @handles, and pasted github.com org or repo URLs (stripping query/hash/repo path).
export function normalizeOrganization(value: string): string {
  const trimmed = value.trim();
  if (PREFIX.test(trimmed)) {
    return trimmed.replace(PREFIX, '').split(/[/?#]/)[0].trim();
  }
  return trimmed.replace(/^@/, '').replace(/\/+$/, '');
}

// GitHub logins: 1-39 letters, digits, or single hyphens, never leading or trailing one.
function isOrganizationLogin(login: string): boolean {
  return login.length >= 1 && login.length <= 39 && /^[A-Za-z0-9]+(?:-[A-Za-z0-9]+)*$/.test(login);
}

export const reportSchema = z.object({
  login: z
    .string()
    .transform(normalizeOrganization)
    .refine(isOrganizationLogin, 'Enter a GitHub organization name.'),
});
