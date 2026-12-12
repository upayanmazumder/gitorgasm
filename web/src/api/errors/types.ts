export interface ApiErrorData {
  message: string;
  status?: number;
  code?: string;
  requestId?: string;
  details?: unknown;
}

export interface ReadFailure {
  message: string;
  signIn: boolean;
  // True when access to the organization was refused or the organization is not visible.
  denied?: boolean;
  // True when the cause is only a failed or unreachable read, with no specific advice.
  generic?: boolean;
  // True when the organization does not exist for this user, so page copy about it would mislead.
  notFound?: boolean;
}
