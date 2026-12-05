export const API_TIMEOUT_MS = 10_000;

export const QUERY_STALE_TIME_MS = 60_000;
export const QUERY_GC_TIME_MS = 5 * 60_000;
// Each operation read makes the API check owner state on GitHub, so 3 seconds keeps a 50-person run near 30 to 60 calls.
export const POLL_INTERVAL_MS = 3000;
