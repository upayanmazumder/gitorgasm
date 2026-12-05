import * as z from 'zod';

import type { components } from '@/api/generated/schema';
import { pageInfoSchema } from '@/components/common';

import { roleSchema } from './request-schema';

const kindSchema = z.enum([
  'invite',
  'team_membership',
  'organization_role',
  'member_removal',
  'team_member_removal',
  'invitation_cancellation',
  'team_create',
  'team_update',
  'team_delete',
]);
const identitySchema = z.object({ id: z.number(), login: z.string() });

export const accessSchema = z.object({
  data: z.object({
    organization: z.string(),
    actor: z.object({ github_id: z.number(), login: z.string() }),
    can_manage: z.boolean(),
    reason: z
      .enum([
        'not_owner',
        'members_permission_required',
        'unsupported_account',
        'installation_suspended',
      ])
      .nullable(),
    max_batch_size: z.number().int().positive(),
  }),
});

export const usersPageSchema = z.object({
  data: z.array(identitySchema),
  next_cursor: z.string().nullable(),
  incomplete_results: z.boolean(),
});

export const peopleStateSchema = z.object({
  last_started_at: z.string().nullable(),
  last_succeeded_at: z.string().nullable(),
  last_finished_at: z.string().nullable(),
  last_error_code: z.string().nullable(),
}) satisfies z.ZodType<components['schemas']['PeopleSyncState']>;

export const membersPageSchema = z.object({
  data: z.array(identitySchema.extend({ role: roleSchema })),
  page: pageInfoSchema,
  state: peopleStateSchema,
}) satisfies z.ZodType<components['schemas']['AdministrationUserPage']>;

export const teamsPageSchema = z.object({
  data: z.array(z.object({ id: z.number(), name: z.string(), slug: z.string() })),
  next_cursor: z.string().nullable(),
});

const summarySchema = z.object({
  id: z.string(),
  kind: kindSchema,
  mode: z.enum(['plan', 'execute']),
  status: z.enum(['queued', 'planning', 'ready', 'running', 'completed', 'interrupted']),
  plan_of: z.string().nullable(),
  plan_expires_at: z.string().nullable(),
  cancel_requested_at: z.string().nullable(),
  team_slug: z.string().nullable(),
  role: roleSchema.nullable(),
  target_count: z.number().int(),
  created_at: z.string(),
  completed_at: z.string().nullable(),
});

const resultStatusSchema = z.enum([
  'queued',
  'running',
  'succeeded',
  'invited',
  'unchanged',
  'failed',
  'unknown',
  'not_attempted',
]);

const resultSchema = z.object({
  target_kind: z.enum(['login', 'invitation', 'team']),
  target_ref: z.string(),
  login: z.string().nullable(),
  status: resultStatusSchema,
  predicted_status: resultStatusSchema.nullable(),
  predicted_code: z.string().nullable(),
  result_id: z.number().int().positive().nullable(),
  result_slug: z.string().nullable(),
  code: z.string().nullable(),
  message: z.string().nullable(),
});

export const operationReceiptSchema = summarySchema.extend({
  payload: z.object({
    name: z.string().optional(),
    description: z.string().optional(),
    privacy: z.enum(['closed', 'secret']).optional(),
  }),
  results: z.array(resultSchema),
});

export const operationSchema = z.object({ data: operationReceiptSchema });

export const operationsPageSchema = z.object({
  data: z.array(summarySchema),
  page: pageInfoSchema,
}) satisfies z.ZodType<components['schemas']['AdministrationOperationPage']>;

export const invitationsPageSchema = z.object({
  data: z.array(
    z.object({
      id: z.number().int().positive(),
      invitee_id: z.number().nullable(),
      invitee_login: z.string().nullable(),
      role: z.string(),
      invited_at: z.string(),
      team_count: z.number().int(),
    })
  ),
  page: pageInfoSchema,
  state: peopleStateSchema,
}) satisfies z.ZodType<components['schemas']['AdministrationInvitationPage']>;

export type Invitation = z.infer<typeof invitationsPageSchema>['data'][number];

export type Kind = z.infer<typeof kindSchema>;
export type Role = z.infer<typeof roleSchema>;
export type Capability = z.infer<typeof accessSchema>['data'];
export type Operation = z.infer<typeof operationSchema>['data'];
export type OperationSummary = z.infer<typeof summarySchema>;
export type TargetResult = z.infer<typeof resultSchema>;
export type ResultStatus = TargetResult['status'];
