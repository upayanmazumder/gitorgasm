package store

import "time"

// SyncGap is the least time between two full syncs of one organization, and between two full
// contribution collections of it. Each organization has its own clock.
const SyncGap = 24 * time.Hour
