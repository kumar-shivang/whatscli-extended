// SPDX-License-Identifier: AGPL-3.0-only

package messages

import (
	"sync"
	"time"
)

const (
	// senderCacheMax bounds the in-memory sender label cache.
	senderCacheMax = 1024
	// senderCachePositiveTTL keeps resolved contact names across chat opens.
	senderCachePositiveTTL = 5 * time.Minute
	// senderCacheFallbackTTL is shorter for unresolved/fallback labels so newly
	// learned contacts or LID mappings appear promptly.
	senderCacheFallbackTTL = 30 * time.Second
)

type senderCacheEntry struct {
	label     string
	expiresAt time.Time
}

// senderLabelCache is a bounded, TTL-expiring cache of resolved sender labels.
// Zero value is ready to use.
type senderLabelCache struct {
	mu      sync.Mutex
	entries map[string]senderCacheEntry
}

func (c *senderLabelCache) get(key string, now time.Time) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return "", false
	}
	if !now.Before(e.expiresAt) {
		delete(c.entries, key)
		return "", false
	}
	return e.label, true
}

func (c *senderLabelCache) set(key, label string, now time.Time, resolved bool) {
	ttl := senderCacheFallbackTTL
	if resolved {
		ttl = senderCachePositiveTTL
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]senderCacheEntry)
	}
	if len(c.entries) >= senderCacheMax {
		// Evict expired entries first; if still full, drop the map to stay bounded.
		for k, e := range c.entries {
			if !now.Before(e.expiresAt) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= senderCacheMax {
			c.entries = make(map[string]senderCacheEntry)
		}
	}
	c.entries[key] = senderCacheEntry{
		label:     label,
		expiresAt: now.Add(ttl),
	}
}

func (c *senderLabelCache) reset() {
	c.mu.Lock()
	c.entries = nil
	c.mu.Unlock()
}
