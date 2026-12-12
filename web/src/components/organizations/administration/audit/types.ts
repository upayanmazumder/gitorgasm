import type { AUDIT_ACTIONS } from './audit-actions';

export type AuditAction = (typeof AUDIT_ACTIONS)[number];

export type AuditActionFilter = 'all' | AuditAction;
