// Package lock provides Redis-backed distributed locks with typed stderr errors.
//
// The lock lives on one Redis deployment and expires after its TTL, so a failover or a paused holder can lead
// to two holders. Use it to avoid duplicate work, not as the only protection of data.
package lock
