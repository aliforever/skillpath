package web

import (
	"crypto/rand"
	"sync"
	"time"

	"github.com/aliforever/skillpath/internal/store"
)

const (
	// pendingTTL is how long a suggestion can be applied after it was
	// shown.
	pendingTTL = 10 * time.Minute
	// maxPending bounds the suggestions kept in memory.
	maxPending = 32
)

// pendingAdvice holds advisor suggestions that were shown but not yet
// applied. The page carries only a random token, so the text that is
// stored on Apply is the text the server validated, not whatever a form
// sends back. Suggestions do not survive a restart; accepted ones do.
type pendingAdvice struct {
	mu    sync.Mutex
	items map[string]pendingItem
	now   func() time.Time
}

type pendingItem struct {
	profileID int64
	// version is the profile version the suggestion was made for.
	version int64
	advice  store.Advice
	expires time.Time
}

func newPendingAdvice(now func() time.Time) *pendingAdvice {
	return &pendingAdvice{items: make(map[string]pendingItem), now: now}
}

// put stores a suggestion and returns the token that redeems it.
func (p *pendingAdvice) put(profileID, version int64, advice store.Advice) string {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.now()
	for token, item := range p.items {
		if !now.Before(item.expires) {
			delete(p.items, token)
		}
	}
	// Still full: drop the suggestion closest to expiring.
	for len(p.items) >= maxPending {
		var oldest string
		for token, item := range p.items {
			if oldest == "" || item.expires.Before(p.items[oldest].expires) {
				oldest = token
			}
		}
		delete(p.items, oldest)
	}

	token := rand.Text()
	p.items[token] = pendingItem{profileID: profileID, version: version, advice: advice, expires: now.Add(pendingTTL)}
	return token
}

// take redeems a token once. It reports false for a token that is
// unknown, expired, already used or issued for another profile.
func (p *pendingAdvice) take(token string, profileID int64) (pendingItem, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	item, ok := p.items[token]
	if !ok || item.profileID != profileID {
		return pendingItem{}, false
	}
	delete(p.items, token)
	if !p.now().Before(item.expires) {
		return pendingItem{}, false
	}
	return item, true
}
