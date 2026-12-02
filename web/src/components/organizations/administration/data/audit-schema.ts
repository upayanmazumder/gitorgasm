import * as z from 'zod';

const auditEntrySchema = z.object({
  id: z.number().int(),
  occurred_at: z.iso.datetime({ offset: true }),
  actor_user_id: z.number().int().nullable(),
  action: z.string(),
  target: z.string().nullable(),
  metadata: z.record(z.string(), z.unknown()),
  request_id: z.string().nullable(),
});

export const auditPageSchema = z.object({
  data: z.array(auditEntrySchema),
  next_cursor: z.string().nullable(),
});

export type AuditEntry = z.infer<typeof auditEntrySchema>;
