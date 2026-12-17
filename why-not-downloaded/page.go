package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"net/http"
)

//go:embed page/why.html
var whyHTML []byte

// dataMark is replaced with what the page needs each time it is served.
var dataMark = []byte("/*DATA*/null")

// fileAnswer is what HolyArrs expects back for a page file. Body goes out as
// base64, which is how Go writes a []byte in JSON.
type fileAnswer struct {
	Status int    `json:"status"`
	Type   string `json:"type,omitempty"`
	Body   []byte `json:"body,omitempty"`
}

// pageData is handed to the page: the reason names, so the page and the
// title sections use the same words, and the titles opened lately.
type pageData struct {
	Labels     map[string]label  `json:"labels"`
	StepLabels map[string]string `json:"step_labels"`
	Waiting    []string          `json:"waiting_states"`
	Recent     []int64           `json:"recent"`
	Upgrades   bool              `json:"upgrades"`
}

func (a *app) answerPage(_ context.Context, j job) (any, string) {
	return serveFile(j, a.pageData()), ""
}

func (a *app) pageData() pageData {
	ws := []string{}
	for s := range waitingStates {
		ws = append(ws, s)
	}
	if a.cfg.Upgrades {
		ws = append(ws, "better_wanted")
	}
	return pageData{Labels: labels, StepLabels: stepLabels, Waiting: ws, Recent: a.recent.list(), Upgrades: a.cfg.Upgrades}
}

// serveFile answers one page file request. The page is a single file.
func serveFile(j job, d pageData) fileAnswer {
	if j.Op != "file" {
		return fileAnswer{Status: http.StatusNotFound}
	}
	var in struct {
		Path string `json:"path"`
	}
	if json.Unmarshal(j.Payload, &in) != nil {
		return fileAnswer{Status: http.StatusBadRequest}
	}
	if in.Path != "why.html" {
		return fileAnswer{Status: http.StatusNotFound}
	}
	return fileAnswer{Status: http.StatusOK, Type: "text/html; charset=utf-8", Body: pageHTML(d)}
}

func pageHTML(d pageData) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(true) // "<" and ">" as \u003c: safe inside <script>
	_ = enc.Encode(d)
	return bytes.Replace(whyHTML, dataMark, bytes.TrimSpace(b.Bytes()), 1)
}
