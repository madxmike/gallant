package strandsdecider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/madxmike/gallant/eval"
)

func TestRegistersProvider(t *testing.T) {
	p, ok := eval.Lookup("strands-decider")
	if !ok {
		t.Fatal("strands-decider provider is not registered")
	}
	if p.URLEnvVar != "STRANDS_DECIDER_HOST" {
		t.Errorf("URLEnvVar = %q, want %q", p.URLEnvVar, "STRANDS_DECIDER_HOST")
	}
	if p.Default == "" {
		t.Error("Default is empty")
	}
	if !p.ModelAdvisory {
		t.Error("ModelAdvisory = false, want true: a deployment answers as the checkpoint it loaded")
	}
}

func TestEvaluateTargetsSystemOne(t *testing.T) {
	got := make(chan struct {
		path string
		auth string
	}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- struct {
			path string
			auth string
		}{r.URL.Path, r.Header.Get("Authorization")}
		json.NewEncoder(w).Encode(map[string]any{"answers": map[string]any{}})
	}))
	defer srv.Close()

	m, err := New(srv.URL, defaultModel)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if _, err := m.Evaluate(context.Background(), strings.NewReader("package main"), nil); err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	capture := <-got
	if capture.path != "/v1/systemone" {
		t.Errorf("path = %q, want %q", capture.path, "/v1/systemone")
	}
	if capture.auth != "" {
		t.Errorf("Authorization = %q, want none", capture.auth)
	}
}

func TestListReadsHealth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"status": "ok", "model": "hobson-2b-recipe"})
	}))
	defer srv.Close()

	m, err := New(srv.URL, "")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	lister, ok := m.(eval.Lister)
	if !ok {
		t.Fatal("a deployment that reports /health must be an eval.Lister")
	}
	got, err := lister.List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if want := []string{"hobson-2b-recipe"}; !reflect.DeepEqual(got, want) {
		t.Errorf("List() = %v, want %v", got, want)
	}
}

func TestEvaluateSerialisesRequests(t *testing.T) {
	var (
		mu          sync.Mutex
		inflight    int
		maxInflight int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		inflight++
		if inflight > maxInflight {
			maxInflight = inflight
		}
		mu.Unlock()

		time.Sleep(20 * time.Millisecond)

		mu.Lock()
		inflight--
		mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"answers": map[string]any{}})
	}))
	defer srv.Close()

	m, err := New(srv.URL, defaultModel)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.Evaluate(context.Background(), strings.NewReader("x"), nil)
		}()
	}
	wg.Wait()

	if maxInflight != 1 {
		t.Errorf("max concurrent requests = %d, want 1", maxInflight)
	}
}

func TestListFailsWhenHealthUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	m, err := New(srv.URL, "")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	lister, ok := m.(eval.Lister)
	if !ok {
		t.Fatal("a deployment that reports /health must be an eval.Lister")
	}
	if _, err := lister.List(context.Background()); err == nil {
		t.Fatal("List() error = nil, want an error when /health is unavailable")
	}
}

func TestNewRejectsAnUnknownScheme(t *testing.T) {
	if _, err := New("ftp://box", ""); err == nil {
		t.Fatal("New(ftp://box) error = nil, want one naming the scheme")
	}
}
