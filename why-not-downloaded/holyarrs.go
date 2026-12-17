package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// pagesHook and sectionsHook are the pages.add and pages.title-section hooks.
const (
	pagesHook    = "/api/v1/plugin-hooks/pages"
	sectionsHook = "/api/v1/plugin-hooks/sections"
)

var errRefused = errors.New("refused")
var errBadRequest = errors.New("bad request")

type holyArrs struct {
	target string
	token  string
	client *http.Client
}

func newHolyArrs(target, token string) *holyArrs {
	// HolyArrs is on loopback: never go through the outbound proxy.
	return &holyArrs{target: target, token: token, client: &http.Client{Transport: &http.Transport{Proxy: nil}}}
}

func (h *holyArrs) do(ctx context.Context, method, path string, body any, timeout time.Duration) (*http.Response, context.CancelFunc, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, nil, err
		}
		rd = bytes.NewReader(b)
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	req, err := http.NewRequestWithContext(cctx, method, h.target+path, rd)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+h.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := h.client.Do(req)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return resp, cancel, nil
}

// send makes a one-shot call and checks the answer.
func (h *holyArrs) send(ctx context.Context, method, path string, body any) error {
	resp, cancel, err := h.do(ctx, method, path, body, 15*time.Second)
	if err != nil {
		return err
	}
	defer cancel()
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: %s", errRefused, bytes.TrimSpace(msg))
	case resp.StatusCode == http.StatusBadRequest:
		return fmt.Errorf("%w: %s", errBadRequest, bytes.TrimSpace(msg))
	case resp.StatusCode >= 300:
		return fmt.Errorf("HolyArrs answered %d: %s", resp.StatusCode, bytes.TrimSpace(msg))
	}
	return nil
}

type job struct {
	ID      string          `json:"id"`
	Op      string          `json:"op"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// next long-polls a hook; nil when no job came.
func (h *holyArrs) next(ctx context.Context, path string) (*job, error) {
	resp, cancel, err := h.do(ctx, http.MethodGet, path, nil, 40*time.Second)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNoContent:
		return nil, nil
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, errRefused
	default:
		return nil, fmt.Errorf("HolyArrs answered %d", resp.StatusCode)
	}
	var j job
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&j); err != nil || j.ID == "" {
		return nil, errors.New("a job could not be read")
	}
	return &j, nil
}

// reply answers one job with data, or with an error when msg is set.
func (h *holyArrs) reply(ctx context.Context, path, id string, data any, msg string) error {
	body := map[string]any{"job": id}
	if msg != "" {
		body["error"] = msg
	} else {
		body["data"] = data
	}
	return h.send(ctx, http.MethodPost, path, body)
}

// getJSON reads one HolyArrs route into out, giving up at the context's
// deadline. Answers over 32 MB are refused.
func (h *holyArrs) getJSON(ctx context.Context, path string, out any) error {
	resp, cancel, err := h.do(ctx, http.MethodGet, path, nil, 15*time.Second)
	if err != nil {
		return err
	}
	defer cancel()
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: %s", errRefused, path)
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%w: %s", errNotFound, path)
	case resp.StatusCode >= 300:
		return fmt.Errorf("HolyArrs answered %d for %s", resp.StatusCode, path)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}

var errNotFound = errors.New("not found")
