import type * as z from 'zod';

import type { auditEntrySchema } from './audit-schema';
import type { operationRequestSchema, roleSchema, teamPayloadSchema } from './request-schema';
import type {
  accessSchema,
  invitationsPageSchema,
  kindSchema,
  operationSchema,
  resultSchema,
  summarySchema,
} from './schemas';

export type Rejection =
  | 'invalid'
  | 'conflict'
  | 'too_many'
  | 'origin'
  | 'access_changed'
  | 'signed_out'
  | 'reauthenticate';

export type EnqueueFailure =
  { kind: 'uncertain'; rateLimited: boolean } | { kind: 'rejected'; rejection: Rejection };

export interface EnqueueVariables {
  idempotencyKey: string;
  body: OperationRequest;
}

export type MemberRole = 'all' | 'member' | 'admin';

export type Invitation = z.infer<typeof invitationsPageSchema>['data'][number];

export type Kind = z.infer<typeof kindSchema>;
export type Role = z.infer<typeof roleSchema>;
export type Capability = z.infer<typeof accessSchema>['data'];
export type Operation = z.infer<typeof operationSchema>['data'];
export type OperationSummary = z.infer<typeof summarySchema>;
export type TargetResult = z.infer<typeof resultSchema>;
export type ResultStatus = TargetResult['status'];

export type AuditEntry = z.infer<typeof auditEntrySchema>;

export type OperationRequest = z.infer<typeof operationRequestSchema>;
export type TeamPayload = z.infer<typeof teamPayloadSchema>;
