import type { Capability } from '../data';

export type BlockedKind =
  'signed_out' | 'reauthorize' | 'no_access' | NonNullable<Capability['reason']>;

export interface NoticeCopy {
  heading: string;
  body: string[];
}
