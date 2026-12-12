import type { Kind, OperationRequest, Rejection, Role } from '../data';
import type { Invitation, TeamPayload } from '../data/types';

export interface Person {
  // Display casing of the first occurrence, without a leading @.
  login: string;
  // login.toLowerCase(), the deduplication key.
  key: string;
  // GitHub ID when the source supplied it.
  id: number | null;
  // True only when the person came from the current-member directory.
  member: boolean;
}

export interface Team {
  slug: string;
  name: string;
}

export interface Draft {
  kind: OperationRequest['kind'];
  people: Person[];
  team: Team | null;
  role: Role | null;
  invitation?: Pick<Invitation, 'id' | 'invitee_login'> | null;
  payload?: TeamPayload;
}

// The reviewed request. The body is built once and never rebuilt from the draft.
export interface Frozen {
  body: OperationRequest;
  teamName: string | null;
  // Logins that the directory did not confirm as members, in request order.
  unconfirmed: string[];
}

export type DraftError =
  'no_people' | 'no_team' | 'no_role' | 'blocked_people' | 'no_invitation' | 'invalid_fields';

export type Phase =
  | { name: 'editing'; errors: DraftError[] }
  | {
      name: 'reviewing';
      request: Frozen;
      acknowledged: boolean;
      ackError: boolean;
      rejection: Rejection | null;
    }
  | { name: 'submitting'; request: Frozen; idempotencyKey: string }
  | { name: 'uncertain'; request: Frozen; idempotencyKey: string; rateLimited: boolean };

export interface WorkspaceState {
  draft: Draft;
  phase: Phase;
}

export interface Actor {
  github_id: number;
  login: string;
}

export interface IncomingPerson {
  login: string;
  id: number | null;
  member: boolean;
}

export interface MergeResult {
  people: Person[];
  added: number;
  duplicates: number;
  total: number;
  overflow: boolean;
}

export type BlockedReason = 'member' | 'self';

export type Acknowledgment = 'owner' | 'outsiders' | 'destructive';

// The shape that both a reviewed request and a stored receipt can describe.
export interface Described {
  kind: Kind;
  count: number;
  role: Role | null;
  teamName: string | null;
}

export type WorkspaceAction =
  | { type: 'setKind'; kind: Draft['kind'] }
  | { type: 'setPeople'; people: Person[] }
  | { type: 'setTeam'; team: Team | null }
  | { type: 'setRole'; role: Role | null }
  | { type: 'setInvitation'; invitation: Draft['invitation'] }
  | { type: 'setPayload'; payload: Draft['payload'] }
  | { type: 'review'; errors: DraftError[]; frozen: Frozen | null }
  | { type: 'edit' }
  | { type: 'acknowledge'; value: boolean }
  | { type: 'ackMissing' }
  | { type: 'submit'; idempotencyKey: string }
  | { type: 'enqueued' }
  | { type: 'rejected'; rejection: Rejection }
  | { type: 'uncertain'; rateLimited: boolean }
  | { type: 'resend' }
  | { type: 'discard' }
  | { type: 'loadRetry'; draft: Draft };

export interface ImportIssue {
  // "Row 4", "Item 3", or "" for pasted text.
  position: string;
  value: string;
}

export type ImportError =
  | 'too_large'
  | 'wrong_type'
  | 'not_utf8'
  | 'no_column'
  | 'unclosed_quote'
  | 'json_syntax'
  | 'json_shape'
  | 'empty';

export type ImportResult =
  | { ok: true; logins: string[]; invalid: ImportIssue[] }
  | { ok: false; error: ImportError; row?: number };
