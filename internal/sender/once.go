package sender

import (
	"crypto/sha256"
	"sync"
	"time"
)

// Once remembers spent tokens until they expire, so a link works one time. It
// is in memory, which is enough for one instance with two-minute tokens.
type Once struct {
	mu   sync.Mutex
	used map[[32]byte]time.Time
}

// Use reports whether this is the token's first use, and records it.
func (o *Once) Use(token string, expires, now time.Time) bool {
	key := sha256.Sum256([]byte(token))
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.used == nil {
		o.used = map[[32]byte]time.Time{}
	}
	for k, end := range o.used {
		if now.After(end) {
			delete(o.used, k)
		}
	}
	if _, seen := o.used[key]; seen {
		return false
	}
	o.used[key] = expires
	return true
}
