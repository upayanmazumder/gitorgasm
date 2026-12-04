const DATE_ONLY = /^\d{4}-\d{2}-\d{2}$/;

// A bare date is a UTC day bucket, never an instant; reading it as one shifts it per zone.
export function parseInstant(value: string | Date | null | undefined): Date | null {
  if (value == null || value === '') return null;
  if (value instanceof Date) return Number.isNaN(value.getTime()) ? null : value;
  if (DATE_ONLY.test(value)) return null;
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}

// The only producer of wire timestamps: the API expects RFC3339 UTC.
export function toServerInstant(date: Date): string {
  return date.toISOString();
}

export function normalizeInstant(value: string): string | null {
  const date = parseInstant(value);
  return date ? toServerInstant(date) : null;
}
