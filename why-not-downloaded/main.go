// Command why-not-downloaded is a HolyArrs plugin that explains, on each
// title page, why the newest searches picked nothing: it sorts every
// release HolyArrs judged by the rule that stopped it.
//
// The plugin answers title sections itself, reading releases with its own
// token, and serves one page that reads the same data through the app's
// postMessage bridge with the viewer's own rights.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const (
	envTarget  = "HOLYARRS_PLUGIN_TARGET"
	envToken   = "HOLYARRS_PLUGIN_TOKEN"
	envSetting = "HOLYARRS_PLUGIN_SETTING_"
)

// Choices of the show_when setting, as the manifest lists them.
const (
	showMissing = "Only when something is missing"
	showAlways  = "On every searched title"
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

	a := newApp(newHolyArrs(target, token), cfg, logger)
	a.run(ctx)
	logger.Print("stopped")
}

// config is the owner's settings.
type config struct {
	WaitingOnly bool `json:"waiting_only"`
	Upgrades    bool `json:"upgrades"`
	ShowNames   bool `json:"show_names"`
}

func loadConfig(getenv func(string) string) config {
	c := config{WaitingOnly: true}
	if v := strings.TrimSpace(getenv(envSetting + "SHOW_WHEN")); v != "" {
		c.WaitingOnly = v != showAlways
	}
	c.Upgrades = getenv(envSetting+"INCLUDE_UPGRADES") == "true"
	c.ShowNames = getenv(envSetting+"SHOW_NAMES") == "true"
	return c
}

type app struct {
	ha     *holyArrs
	cfg    config
	log    *log.Logger
	cards  *cardCache
	recent *recentTitles
}

func newApp(ha *holyArrs, cfg config, logger *log.Logger) *app {
	return &app{ha: ha, cfg: cfg, log: logger, cards: newCardCache(), recent: &recentTitles{}}
}

func (a *app) run(ctx context.Context) {
	done := make(chan struct{}, 2)
	go func() { defer func() { done <- struct{}{} }(); a.loop(ctx, pagesHook, "pages.add", a.answerPage) }()
	go func() {
		defer func() { done <- struct{}{} }()
		a.loop(ctx, sectionsHook, "pages.title-section", a.answerSection)
	}()
	a.declarePages(ctx)
	<-done
	<-done
}

// declarePages tells HolyArrs about the page, retrying until it works or the
// plugin stops.
func (a *app) declarePages(ctx context.Context) {
	pages := []map[string]any{{"id": "why", "title": "Why not downloaded?", "file": "why.html"}}
	wait := time.Second
	for {
		err := a.ha.send(ctx, http.MethodPut, pagesHook, pages)
		if err == nil {
			a.log.Print("Why not downloaded? page is ready")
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

// loop takes jobs from one hook until the plugin stops. Each job is
// answered on its own goroutine, so a slow title never holds up the next.
func (a *app) loop(ctx context.Context, hook, scope string, answer func(context.Context, job) (any, string)) {
	var wait time.Duration
	busy := make(chan struct{}, 8)
	for ctx.Err() == nil {
		began := time.Now()
		j, err := a.ha.next(ctx, hook)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if errors.Is(err, errRefused) {
				wait = time.Minute
				a.log.Printf("HolyArrs refused %s; approve %s on the Plugins page. Asking again in %s", hook, scope, wait)
			} else {
				wait = min(max(2*wait, time.Second), time.Minute)
				a.log.Printf("HolyArrs did not answer %s (%v); asking again in %s", hook, err, wait)
			}
			if !sleep(ctx, wait) {
				return
			}
			continue
		}
		wait = 0
		if j == nil {
			// 204: nothing asked. Don't spin if HolyArrs answers fast.
			if time.Since(began) < time.Second && !sleep(ctx, time.Second) {
				return
			}
			continue
		}
		select {
		case busy <- struct{}{}:
		case <-ctx.Done():
			return
		}
		go func(j job) {
			defer func() { <-busy }()
			data, msg := answer(ctx, j)
			if err := a.ha.reply(ctx, hook, j.ID, data, msg); err != nil && ctx.Err() == nil {
				a.log.Printf("could not answer %s: %v", hook, err)
			}
		}(*j)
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
