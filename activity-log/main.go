// Command activity-log is a HolyArrs plugin that adds a Live Activity page:
// what HolyArrs is searching for, downloading and importing right now, and a
// short timeline of what just happened, in plain words.
//
// The plugin itself only declares the page and serves its one file. The page
// reads HolyArrs through the app's postMessage bridge, as the plugin, so it
// sees only what this plugin's permissions allow. Nothing is changed and
// nothing is stored.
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

	a := &app{ha: newHolyArrs(target, token), cfg: cfg, log: logger}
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
	ha  *holyArrs
	cfg config
	log *log.Logger
}

func (a *app) run(ctx context.Context) {
	done := make(chan struct{})
	go func() { defer close(done); a.pagesLoop(ctx) }()
	a.declarePages(ctx)
	<-done
}

// declarePages tells HolyArrs about the page, retrying until it works or the
// plugin stops.
func (a *app) declarePages(ctx context.Context) {
	pages := []map[string]string{{"id": "activity", "title": "Live Activity", "file": "activity.html"}}
	wait := time.Second
	for {
		err := a.ha.send(ctx, http.MethodPut, pagesHook, pages)
		if err == nil {
			a.log.Print("Live Activity page is ready under Plugins")
			return
		}
		if ctx.Err() != nil {
			return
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
		ans := serveFile(*j, a.cfg)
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
