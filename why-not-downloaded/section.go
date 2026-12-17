package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"time"
)

const (
	// HolyArrs waits 2 seconds for a section. Answer within this, and let a
	// slower read finish in the background for the next visit.
	sectionBudget = 1600 * time.Millisecond
	// cardFresh is how long a card is reused without asking HolyArrs again.
	cardFresh = 45 * time.Second
	// cardKeep is how long an old card may stand in while a new one is read.
	cardKeep = 30 * time.Minute
	// pageSize and pagesMax bound one title's read: 2000 releases.
	pageSize = 500
	pagesMax = 4
)

// answerSection answers one title section job: a card, or nil to show nothing.
func (a *app) answerSection(ctx context.Context, j job) (any, string) {
	if j.Op != "section" {
		return nil, "unknown op " + j.Op
	}
	var in struct {
		TitleID int64 `json:"title_id"`
	}
	if json.Unmarshal(j.Payload, &in) != nil || in.TitleID <= 0 {
		return nil, "bad title id"
	}
	a.recent.add(in.TitleID)
	c, err := a.cards.get(ctx, in.TitleID, sectionBudget, func(ctx context.Context) (*card, error) {
		return a.readCard(ctx, in.TitleID)
	})
	if err != nil {
		if !errors.Is(err, context.DeadlineExceeded) {
			a.log.Printf("title %d: %v", in.TitleID, err)
		}
		return nil, "" // say nothing rather than something wrong
	}
	if c == nil {
		return nil, ""
	}
	return c, ""
}

// readCard asks HolyArrs about one title and writes its card; nil when
// there is nothing to say.
func (a *app) readCard(ctx context.Context, titleID int64) (*card, error) {
	var t titleInfo
	if err := a.ha.getJSON(ctx, fmt.Sprintf("/api/v1/titles/%d", titleID), &t); err != nil {
		if errors.Is(err, errNotFound) {
			return nil, nil // not in the Library: nothing was searched
		}
		return nil, err
	}
	var eps []episode
	if t.Kind == "show" {
		var e struct {
			Episodes []episode `json:"episodes"`
		}
		if err := a.ha.getJSON(ctx, fmt.Sprintf("/api/v1/titles/%d/episodes", titleID), &e); err != nil {
			return nil, err
		}
		eps = e.Episodes
	}
	ra, err := a.readReleases(ctx, titleID, nil)
	if err != nil {
		return nil, err
	}
	s, ok := summarize(t, eps, ra, a.cfg.WaitingOnly, a.cfg.Upgrades)
	if !ok {
		return nil, nil
	}
	c := buildCard(s, time.Now(), a.cfg.ShowNames)
	return &c, nil
}

// readReleases reads the releases of a title's newest searches, page by
// page, up to pagesMax pages.
func (a *app) readReleases(ctx context.Context, titleID int64, extra url.Values) (releasesAnswer, error) {
	var all releasesAnswer
	for p := 0; p < pagesMax; p++ {
		q := url.Values{"limit": {fmt.Sprint(pageSize)}, "offset": {fmt.Sprint(p * pageSize)}}
		for k, v := range extra {
			q[k] = v
		}
		var ra releasesAnswer
		if err := a.ha.getJSON(ctx, fmt.Sprintf("/api/v1/titles/%d/releases?%s", titleID, q.Encode()), &ra); err != nil {
			return all, err
		}
		if p == 0 {
			all = ra
		} else {
			all.Releases = append(all.Releases, ra.Releases...)
		}
		if len(ra.Releases) < pageSize || len(all.Releases) >= ra.Total {
			break
		}
	}
	return all, nil
}

// cardCache keeps each title's card for a short while and reads each title
// at most once at a time.
type cardCache struct {
	mu      sync.Mutex
	entries map[int64]*cacheEntry
	now     func() time.Time
}

type cacheEntry struct {
	card    *card
	at      time.Time
	reading chan struct{} // closed when the read in flight ends
	err     error
}

func newCardCache() *cardCache {
	return &cardCache{entries: map[int64]*cacheEntry{}, now: time.Now}
}

// get answers from the cache while it is fresh. Otherwise it reads (or
// joins the read in flight) and waits up to budget; past that it hands
// back the older card, if one is young enough, and leaves the read running.
func (c *cardCache) get(ctx context.Context, id int64, budget time.Duration, read func(context.Context) (*card, error)) (*card, error) {
	c.mu.Lock()
	e := c.entries[id]
	now := c.now()
	if e != nil && e.reading == nil && now.Sub(e.at) < cardFresh {
		defer c.mu.Unlock()
		return e.card, e.err
	}
	if e == nil {
		e = &cacheEntry{}
		c.entries[id] = e
	}
	if e.reading == nil {
		done := make(chan struct{})
		e.reading = done
		go func() {
			// Not tied to the job: a read that runs past the budget still
			// fills the cache for the next visit.
			rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
			defer cancel()
			cd, err := read(rctx)
			c.mu.Lock()
			if err == nil || e.card == nil {
				e.card, e.err = cd, err
			}
			e.at, e.reading = c.now(), nil
			c.mu.Unlock()
			close(done)
		}()
	}
	reading := e.reading
	c.prune(now)
	c.mu.Unlock()

	t := time.NewTimer(budget)
	defer t.Stop()
	select {
	case <-reading:
		c.mu.Lock()
		defer c.mu.Unlock()
		return e.card, e.err
	case <-t.C:
	case <-ctx.Done():
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e.card != nil && c.now().Sub(e.at) < cardKeep {
		return e.card, nil
	}
	return nil, context.DeadlineExceeded
}

// prune drops old cards; c.mu is held.
func (c *cardCache) prune(now time.Time) {
	if len(c.entries) < 500 {
		return
	}
	for id, e := range c.entries {
		if e.reading == nil && now.Sub(e.at) > cardKeep {
			delete(c.entries, id)
		}
	}
}

// recentTitles are the titles whose pages were opened lately, newest
// first, so the breakdown page can offer them.
type recentTitles struct {
	mu  sync.Mutex
	ids []int64
}

const recentMax = 12

func (r *recentTitles) add(id int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []int64{id}
	for _, x := range r.ids {
		if x != id && len(out) < recentMax {
			out = append(out, x)
		}
	}
	r.ids = out
}

func (r *recentTitles) list() []int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]int64{}, r.ids...)
}
