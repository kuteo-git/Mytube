package api

import (
	"sync"
	"time"
)

const (
	// How long a channel's tab is kept. A new upload shows this late at most,
	// and opening a channel again, or going back to it, is the common case.
	channelListingTTL = 10 * time.Minute
	// Pages kept per tab; the oldest goes first.
	channelListingPages = 256
)

// keptListings keeps YouTube's answers for one of a channel's tabs, by
// channel and page. The zero value is ready to use.
type keptListings[T any] struct {
	mu    sync.Mutex
	now   func() time.Time
	kept  map[string]keptListing[T]
	order []string
}

type keptListing[T any] struct {
	answer T
	at     time.Time
}

func (k *keptListings[T]) clock() time.Time {
	if k.now == nil {
		return time.Now()
	}
	return k.now()
}

func (k *keptListings[T]) get(key string) (T, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	entry, ok := k.kept[key]
	if !ok || k.clock().Sub(entry.at) > channelListingTTL {
		var none T
		return none, false
	}
	return entry.answer, true
}

func (k *keptListings[T]) keep(key string, answer T) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.kept == nil {
		k.kept = map[string]keptListing[T]{}
	}
	if _, held := k.kept[key]; !held {
		k.order = append(k.order, key)
	}
	k.kept[key] = keptListing[T]{answer: answer, at: k.clock()}
	for len(k.order) > channelListingPages {
		delete(k.kept, k.order[0])
		k.order = k.order[1:]
	}
}
