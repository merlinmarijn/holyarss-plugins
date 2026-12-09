package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLoadConfigDefaultsAndClamps(t *testing.T) {
	c := loadConfig(func(string) string { return "" })
	if c != (config{RefreshSec: 3, ShowDownloads: true, RecentCount: 40}) {
		t.Fatalf("defaults: %+v", c)
	}
	env := map[string]string{
		envSetting + "REFRESH":         "1",
		envSetting + "RECENT_COUNT":    "5000",
		envSetting + "SHOW_BACKGROUND": "true",
		envSetting + "SHOW_DOWNLOADS":  "false",
	}
	c = loadConfig(func(k string) string { return env[k] })
	if c.RefreshSec != 2 || c.RecentCount != 200 || !c.ShowBackground || c.ShowDownloads {
		t.Fatalf("clamped: %+v", c)
	}
}

func TestServeFile(t *testing.T) {
	cfg := config{RefreshSec: 7, ShowDownloads: true, RecentCount: 40}
	ans := serveFile(job{ID: "1", Op: "file", Payload: json.RawMessage(`{"path":"activity.html"}`)}, cfg)
	if ans.Status != 200 || !strings.HasPrefix(ans.Type, "text/html") {
		t.Fatalf("page: %d %q", ans.Status, ans.Type)
	}
	if bytes.Contains(ans.Body, settingsMark) || !bytes.Contains(ans.Body, []byte(`"refresh_sec":7`)) {
		t.Fatal("settings were not put into the page")
	}
	for _, p := range []string{"other.html", "../activity.html", ""} {
		raw, _ := json.Marshal(map[string]string{"path": p})
		if a := serveFile(job{ID: "2", Op: "file", Payload: raw}, cfg); a.Status != 404 {
			t.Fatalf("%q: want 404, got %d", p, a.Status)
		}
	}
	if a := serveFile(job{ID: "3", Op: "other"}, cfg); a.Status != 404 {
		t.Fatalf("unknown op: %d", a.Status)
	}
}

func TestPageMarkPresentOnce(t *testing.T) {
	if n := bytes.Count(activityHTML, settingsMark); n != 1 {
		t.Fatalf("settings mark found %d times", n)
	}
}

// TestRunAgainstFakeHolyArrs declares the page, answers one file request and
// stops cleanly when the context ends.
func TestRunAgainstFakeHolyArrs(t *testing.T) {
	var mu sync.Mutex
	var declared []map[string]string
	var answered map[string]any
	served := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPut && r.URL.Path == pagesHook:
			_ = json.NewDecoder(r.Body).Decode(&declared)
			w.WriteHeader(204)
		case r.Method == http.MethodGet && r.URL.Path == pagesHook:
			if served {
				w.WriteHeader(204)
				return
			}
			served = true
			_, _ = io.WriteString(w, `{"id":"j1","op":"file","payload":{"path":"activity.html"}}`)
		case r.Method == http.MethodPost && r.URL.Path == pagesHook:
			_ = json.NewDecoder(r.Body).Decode(&answered)
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	a := &app{ha: newHolyArrs(srv.URL, "tok"), cfg: loadConfig(func(string) string { return "" }), log: log.New(io.Discard, "", 0)}
	done := make(chan struct{})
	go func() { a.run(ctx); close(done) }()

	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		ok := declared != nil && answered != nil
		mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("page was not declared and served in time")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("did not stop after the context ended")
	}

	if len(declared) != 1 || declared[0]["id"] != "activity" || declared[0]["file"] != "activity.html" {
		t.Fatalf("declared: %v", declared)
	}
	if answered["job"] != "j1" {
		t.Fatalf("answer: %v", answered)
	}
	data, _ := answered["data"].(map[string]any)
	if data["status"] != float64(200) || data["body"] == "" {
		t.Fatalf("answer data: %v", data)
	}
}
