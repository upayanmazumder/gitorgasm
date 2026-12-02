import * as z from 'zod';

export const LOGIN_PATTERN = /^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$/;
const TEAM_SLUG_PATTERN = /^[a-z0-9][a-z0-9_-]{0,99}$/;
export const roleSchema = z.enum(['member', 'admin']);
const mode = z.enum(['plan', 'execute']);
const logins = z
  .array(z.strictObject({ kind: z.literal('login'), login: z.string().regex(LOGIN_PATTERN) }))
  .min(1)
  .max(50);
const teams = z.tuple([
  z.strictObject({ kind: z.literal('team'), slug: z.string().regex(TEAM_SLUG_PATTERN) }),
]);
const text = (max: number, newline = false) =>
  z
    .string()
    .refine(
      value =>
        [...value].length <= max &&
        ![...value].some(char => /\p{Cc}/u.test(char) && !(newline && char === '\n'))
    );
const name = text(100).refine(value => value.trim().length > 0);
const description = text(1024, true);
const privacy = z.enum(['closed', 'secret']);
export const teamPayloadSchema = z.strictObject({
  name: name.optional(),
  description: description.optional(),
  privacy: privacy.optional(),
});
const updatePayload = teamPayloadSchema.refine(
  value => Object.values(value).some(field => field !== undefined),
  'Choose at least one field to update.'
);

export const operationRequestSchema = z
  .discriminatedUnion('kind', [
    z.strictObject({
      kind: z.literal('invite'),
      mode,
      targets: logins,
      role: z.literal('member').optional(),
    }),
    z.strictObject({
      kind: z.literal('team_membership'),
      mode,
      targets: logins,
      team_slug: z.string().regex(TEAM_SLUG_PATTERN),
      role: z.literal('member').optional(),
    }),
    z.strictObject({
      kind: z.literal('organization_role'),
      mode,
      targets: logins,
      role: roleSchema,
    }),
    z.strictObject({ kind: z.literal('member_removal'), mode, targets: logins }),
    z.strictObject({
      kind: z.literal('team_member_removal'),
      mode,
      targets: logins,
      team_slug: z.string().regex(TEAM_SLUG_PATTERN),
    }),
    z.strictObject({
      kind: z.literal('invitation_cancellation'),
      mode,
      targets: z.tuple([
        z.strictObject({ kind: z.literal('invitation'), id: z.number().int().positive() }),
      ]),
    }),
    z.strictObject({
      kind: z.literal('team_create'),
      mode,
      targets: z.tuple([]),
      payload: z.strictObject({ name, description: description.optional(), privacy }),
    }),
    z.strictObject({
      kind: z.literal('team_update'),
      mode,
      targets: teams,
      payload: updatePayload,
    }),
    z.strictObject({ kind: z.literal('team_delete'), mode, targets: teams }),
  ])
  .refine(
    value => new TextEncoder().encode(JSON.stringify(value)).length <= 16 * 1024,
    'Requests must not exceed 16 KiB.'
  );

export type OperationRequest = z.infer<typeof operationRequestSchema>;
export type TeamPayload = z.infer<typeof teamPayloadSchema>;
