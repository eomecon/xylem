package core

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// A config write (AddModel/SaveConfig -> refresh -> r.mu.Lock) used to block
// for the whole upstream call because HandleWithFallback / StreamWithFallback
// held r.mu.RLock across the network. While that writer waited, every RLock
// blocked too — including the nested Select() inside the in-flight request, so
// the gateway deadlocked permanently and the console could no longer read
// /api/config, /api/providers or /api/stats. This test keeps a request in
// flight and requires AddModel to finish while it is still blocked upstream.
func TestAddModelDoesNotBlockOnInFlightRequest(t *testing.T) {
	for _, mode := range []string{"chat", "stream"} {
		t.Run(mode, func(t *testing.T) {
			started := make(chan struct{})
			release := make(chan struct{})
			var startedOnce sync.Once
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				startedOnce.Do(func() { close(started) })
				<-release
				if mode == "stream" {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"id\":\"x\",\"model\":\"gpt-4o\",\"choices\":[{\"index\":0,"+
						"\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"id":"x","model":"gpt-4o","choices":[{"index":0,`+
					`"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],`+
					`"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
			}))
			defer srv.Close()
			defer unblock()

			path := writeConfig(t, buildConfig(srv.URL))
			reg, err := LoadRegistry(path)
			if err != nil {
				t.Fatal(err)
			}
			InitRegistry(reg)

			reqDone := make(chan error, 1)
			go func() {
				req := &ChatRequest{
					Model:    "gpt-4o",
					Messages: []Message{{Role: "user", Content: "hi"}},
				}
				if mode == "stream" {
					_, err := StreamChat(req, func(Chunk) error { return nil })
					reqDone <- err
					return
				}
				_, err := HandleChat(req)
				reqDone <- err
			}()

			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("request never reached the upstream")
			}

			addDone := make(chan error, 1)
			go func() {
				addDone <- AddModel(ModelAddRequest{
					Provider: "openai-gpt",
					Model:    ModelConfig{Name: "gpt-4o-added"},
				})
			}()
			select {
			case err := <-addDone:
				if err != nil {
					t.Fatalf("AddModel failed: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("AddModel blocked while a request was in flight (registry lock held across upstream I/O)")
			}

			views, err := ListProviders()
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, p := range views {
				for _, m := range p.Models {
					if m.Name == "gpt-4o-added" {
						found = true
					}
				}
			}
			if !found {
				t.Fatal("new model is missing from the refreshed registry")
			}

			unblock()
			select {
			case err := <-reqDone:
				if err != nil {
					t.Fatalf("in-flight request failed: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("in-flight request did not finish after the upstream was released")
			}
		})
	}
}
