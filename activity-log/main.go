// Command activity-log is a HolyArrs plugin that adds a Live Activity page:
// what HolyArrs is searching for, downloading and importing right now, and a
// short timeline of what just happened, in plain words.
//
// The plugin itself only declares the page and serves its one file. The page
// uses the app's postMessage bridge for live data and confirmed decisions.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	envTarget  = "HOLYARRS_PLUGIN_TARGET"
	envToken   = "HOLYARRS_PLUGIN_TOKEN"
	envSetting = "HOLYARRS_PLUGIN_SETTING_"
	envData    = "HOLYARRS_PLUGIN_DATA"
)

func main() {
	logger := log.New(os.Stderr, "", 0)
	cfg := loadConfig(os.Getenv)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	target, token := strings.TrimRight(os.Getenv(envTarget), "/"), os.Getenv(envToken)
	if target == "" || token == "" {
		// Run by hand (go run .): nothing to talk to. Wait for Ctrl+C so the
		// clean stop can still be checked.
		logger.Print("no HolyArrs address or token; running idle until stopped")
		<-ctx.Done()
		logger.Print("stopped")
		return
	}

	a := &app{ha: newHolyArrs(target, token), cfg: cfg, log: logger, snaps: newSnapStore(os.Getenv(envData))}
	a.run(ctx)
	logger.Print("stopped")
}

// config is the owner's settings, already checked and clamped.
type config struct {
	RefreshSec     int  `json:"refresh_sec"`
	ShowBackground bool `json:"show_background"`
	ShowDownloads  bool `json:"show_downloads"`
	RecentCount    int  `json:"recent_count"`
}

func loadConfig(getenv func(string) string) config {
	c := config{RefreshSec: 5, ShowBackground: false, ShowDownloads: true, RecentCount: 40}
	if n, err := strconv.Atoi(strings.TrimSpace(getenv(envSetting + "REFRESH"))); err == nil {
		c.RefreshSec = min(max(n, 2), 60)
	}
	if n, err := strconv.Atoi(strings.TrimSpace(getenv(envSetting + "RECENT_COUNT"))); err == nil {
		c.RecentCount = min(max(n, 10), 200)
	}
	if v := getenv(envSetting + "SHOW_BACKGROUND"); v != "" {
		c.ShowBackground = v == "true"
	}
	if v := getenv(envSetting + "SHOW_DOWNLOADS"); v != "" {
		c.ShowDownloads = v == "true"
	}
	return c
}

type app struct {
	ha    *holyArrs
	cfg   config
	log   *log.Logger
	snaps *snapStore // why each finished search grabbed what it did
}

func (a *app) run(ctx context.Context) {
	if a.snaps == nil {
		a.snaps = newSnapStore("")
	}
	done := make(chan struct{})
	go func() { defer close(done); a.pagesLoop(ctx) }()
	watched := make(chan struct{})
	go func() { defer close(watched); a.watchSearches(ctx) }()
	a.declarePages(ctx)
	<-done
	<-watched
}

// declarePages tells HolyArrs about the page, retrying until it works or the
// plugin stops.
func (a *app) declarePages(ctx context.Context) {
	// HolyArrs sorts its own links first on ties. Weight 0 puts us after Downloads.
	page := map[string]any{
		"id": "activity", "title": "Live Activity", "file": "activity.html",
		"sidebar": map[string]any{"section": "activity", "weight": 0},
	}
	pages := []map[string]any{page}
	wait := time.Second
	for {
		err := a.ha.send(ctx, http.MethodPut, pagesHook, pages)
		if err == nil {
			a.log.Print("Live Activity page is ready")
			return
		}
		if ctx.Err() != nil {
			return
		}
		// Older hosts reject unknown page fields. Retry once without the suggestion.
		if errors.Is(err, errBadRequest) && page["sidebar"] != nil {
			delete(page, "sidebar")
			a.log.Print("HolyArrs rejected the sidebar suggestion; retrying without it")
			continue
		}
		if errors.Is(err, errRefused) {
			a.log.Printf("HolyArrs refused the page (%v); approve the pages.add permission on the Plugins page", err)
			return
		}
		a.log.Printf("could not add the page yet: %v", err)
		if !sleep(ctx, wait) {
			return
		}
		wait = min(wait*2, time.Minute)
	}
}

// pagesLoop answers page file requests until the plugin stops.
func (a *app) pagesLoop(ctx context.Context) {
	var wait time.Duration
	for ctx.Err() == nil {
		began := time.Now()
		j, err := a.ha.next(ctx, pagesHook)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if errors.Is(err, errRefused) {
				wait = time.Minute
				a.log.Printf("HolyArrs refused the page hook; approve pages.add on the Plugins page. Asking again in %s", wait)
			} else {
				wait = min(max(2*wait, time.Second), time.Minute)
				a.log.Printf("HolyArrs did not answer the page hook (%v); asking again in %s", err, wait)
			}
			if !sleep(ctx, wait) {
				return
			}
			continue
		}
		wait = 0
		if j == nil {
			// 204: nobody opened the page. Don't spin if HolyArrs answers fast.
			if time.Since(began) < time.Second && !sleep(ctx, time.Second) {
				return
			}
			continue
		}
		ans := serveFile(*j, a.cfg, a.snaps.all())
		if err := a.ha.reply(ctx, pagesHook, j.ID, ans, ""); err != nil && ctx.Err() == nil {
			a.log.Printf("could not answer a page request: %v", err)
		}
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
