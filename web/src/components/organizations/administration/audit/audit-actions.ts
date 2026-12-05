export const AUDIT_ACTIONS = [
  'organization.administration_requested',
  'organization.administration_planned',
  'organization.administration_confirmed',
  'organization.administration_item',
  'organization.administration_completed',
  'organization.administration_cancelled',
  'organization.scoring_preset_saved',
  'organization.scoring_preset_deleted',
  'organization.scoring_preset_activated',
] as const;

export type AuditAction = (typeof AUDIT_ACTIONS)[number];

export type AuditActionFilter = 'all' | AuditAction;

function label(action: AuditAction): string {
  const text = action.replace('organization.', '').replaceAll('_', ' ');
  return text.charAt(0).toUpperCase() + text.slice(1);
}

export const ACTION_OPTIONS: { value: AuditActionFilter; label: string }[] = [
  { value: 'all', label: 'All actions' },
  ...AUDIT_ACTIONS.map(action => ({ value: action, label: label(action) })),
];
