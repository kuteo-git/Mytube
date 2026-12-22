package api

import (
	"context"
	"sync"
	"time"
)

// commentPage is how many top-level comments a page of them holds.
//
// YouTube's comments are read from it a page at a time, as they are scrolled
// to: read whole, a video with 60,000 comments took minutes and every client
// gave up waiting. yt-dlp cannot carry on from where an earlier read stopped,
// so a later page reads the first ones again (2.4 s for 20, 3.3 s for 60,
// 6.5 s for 200, measured direct; 18-38 s a page through the proxy), and the
// catalogue keeps only the new ones.
const commentPage = 20

// commentsAheadPages is how far ahead of the page being answered YouTube's
// comments are read once the next page is not wholly held: a read through the
// proxy took 15-40 s, about the same for 20 comments or for 80.
const commentsAheadPages = 4

// commentsAheadTimeout bounds a read of the next page made before anybody
// scrolled to it.
const commentsAheadTimeout = 2 * time.Minute

// commentsRead is what the gateway knows about reading each video's comments
// from YouTube. In memory: after a restart the end costs one more read to
// find again, and a window already read is read once more.
type commentsRead struct {
	mu sync.Mutex
	// ended: YouTube has no more than were read.
	ended map[string]bool
	// readUpTo: the most top-level comments a read has asked for and got.
	readUpTo map[string]int
	// turn: one read per video at a time, so a scroll waits for the read
	// ahead instead of asking YouTube for the same comments beside it.
	turn map[string]chan struct{}
	// ahead counts the reads made before anybody asked, for tests to wait on.
	ahead sync.WaitGroup
}

func (g *Gateway) commentsEnded(videoID string) bool {
	g.comments.mu.Lock()
	defer g.comments.mu.Unlock()
	return g.comments.ended[videoID]
}

// readComments brings YouTube's first upTo top-level comments into the
// catalogue, unless a read already has, answering how many were new.
func (g *Gateway) readComments(ctx context.Context, videoID string, upTo int) (int32, error) {
	c := &g.comments
	c.mu.Lock()
	if c.turn == nil {
		c.turn = map[string]chan struct{}{}
		c.ended = map[string]bool{}
		c.readUpTo = map[string]int{}
	}
	turn, ok := c.turn[videoID]
	if !ok {
		turn = make(chan struct{}, 1)
		c.turn[videoID] = turn
	}
	c.mu.Unlock()

	select {
	case turn <- struct{}{}:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	defer func() { <-turn }()

	c.mu.Lock()
	done := c.ended[videoID] || c.readUpTo[videoID] >= upTo
	c.mu.Unlock()
	if done {
		return 0, nil
	}

	read, imported, err := g.importComments(ctx, videoID, upTo)
	if err != nil {
		return 0, err
	}
	c.mu.Lock()
	c.readUpTo[videoID] = max(c.readUpTo[videoID], upTo)
	if read < upTo {
		c.ended[videoID] = true
	}
	c.mu.Unlock()
	return imported, nil
}

// readCommentsAhead reads the page after the one being answered, so that
// scrolling to it waits for a read already under way, or for none.
func (g *Gateway) readCommentsAhead(videoID string, upTo int) {
	g.comments.ahead.Add(1)
	go func() {
		defer g.comments.ahead.Done()
		ctx, cancel := context.WithTimeout(context.Background(), commentsAheadTimeout)
		defer cancel()
		if _, err := g.readComments(ctx, videoID, upTo); err != nil {
			g.logger.Warn("fetch comments refused", "video", videoID, "error", err)
		}
	}()
}
