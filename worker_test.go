package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestWorkerPublishesThresholdOnce(t *testing.T) {
	var xCalls atomic.Int32
	xServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		xCalls.Add(1)
		_, _ = w.Write([]byte(`{"data":{"id":"x-1"}}`))
	}))
	defer xServer.Close()

	created := time.Date(2026, 7, 27, 21, 1, 0, 0, time.UTC)
	hvServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"ok":true,"post":{"id":"post-1","title":"Ship it","state":"visible","score":5,"createdAt":%q}}`, created.Format(time.RFC3339))
	}))
	defer hvServer.Close()

	worker, store := testWorker(t, hvServer, xServer, created.Add(-time.Minute), 5)
	if err := worker.evaluateID(context.Background(), "post-1"); err != nil {
		t.Fatalf("evaluateID: %v", err)
	}
	if err := worker.evaluateID(context.Background(), "post-1"); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if xCalls.Load() != 1 || !store.isPublished("post-1") {
		t.Fatalf("xCalls=%d state=%+v", xCalls.Load(), store.state)
	}
}

func TestWorkerSkipsIneligiblePosts(t *testing.T) {
	activation := time.Date(2026, 7, 27, 21, 0, 0, 0, time.UTC)
	deletedAt := activation.Add(time.Minute)
	for name, post := range map[string]HVPost{
		"below threshold":   {ID: "post-1", Title: "Ship it", State: "visible", Score: 4, CreatedAt: activation.Add(time.Minute)},
		"before activation": {ID: "post-1", Title: "Ship it", State: "visible", Score: 5, CreatedAt: activation.Add(-time.Second)},
		"not visible":       {ID: "post-1", Title: "Ship it", State: "hidden", Score: 5, CreatedAt: activation.Add(time.Minute)},
		"deleted":           {ID: "post-1", Title: "Ship it", State: "visible", Score: 5, CreatedAt: activation.Add(time.Minute), DeletedAt: &deletedAt},
		"missing ID":        {Title: "Ship it", State: "visible", Score: 5, CreatedAt: activation.Add(time.Minute)},
		"missing title":     {ID: "post-1", State: "visible", Score: 5, CreatedAt: activation.Add(time.Minute)},
		"missing createdAt": {ID: "post-1", Title: "Ship it", State: "visible", Score: 5},
	} {
		t.Run(name, func(t *testing.T) {
			worker, store := testWorker(t, nil, nil, activation, 5)
			if err := worker.evaluate(context.Background(), post); err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			if len(store.state.Posts) != 0 {
				t.Fatalf("state = %+v", store.state)
			}
		})
	}
}

func TestWorkerRunProcessesQueueAndStops(t *testing.T) {
	created := time.Date(2026, 7, 27, 21, 1, 0, 0, time.UTC)
	hvServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/posts" {
			_, _ = w.Write([]byte(`{"posts":[],"hasMore":false}`))
			return
		}
		fmt.Fprintf(w, `{"post":{"id":"post-1","title":"Ship it","state":"visible","score":5,"createdAt":%q}}`, created.Format(time.RFC3339))
	}))
	defer hvServer.Close()
	xServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"id":"x-1"}}`))
	}))
	defer xServer.Close()

	worker, store := testWorker(t, hvServer, xServer, created.Add(-time.Minute), 5)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	queue := make(chan string, 1)
	go func() {
		worker.run(ctx, queue, time.Hour)
		close(done)
	}()
	queue <- "post-1"

	deadline := time.After(2 * time.Second)
	for {
		data, err := os.ReadFile(store.path)
		var persisted State
		if err == nil && json.Unmarshal(data, &persisted) == nil {
			if _, ok := persisted.Posts["post-1"]; ok {
				break
			}
		}
		select {
		case <-deadline:
			t.Fatal("worker did not persist queued post")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker did not stop after cancellation")
	}
}

func TestWorkerRetriesFailedXPost(t *testing.T) {
	var calls atomic.Int32
	xServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "temporary", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"id":"x-1"}}`))
	}))
	defer xServer.Close()

	activation := time.Date(2026, 7, 27, 21, 0, 0, 0, time.UTC)
	worker, store := testWorker(t, nil, xServer, activation, 5)
	post := HVPost{ID: "post-1", Title: "Ship it", State: "visible", Score: 5, CreatedAt: activation.Add(time.Minute)}
	if err := worker.evaluate(context.Background(), post); err == nil {
		t.Fatal("first publish unexpectedly succeeded")
	}
	if store.isPublished(post.ID) {
		t.Fatal("failed publish was recorded")
	}
	if err := worker.evaluate(context.Background(), post); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if calls.Load() != 2 || !store.isPublished(post.ID) {
		t.Fatalf("calls=%d state=%+v", calls.Load(), store.state)
	}
}

func TestWorkerRecordsDuplicateXPost(t *testing.T) {
	var calls atomic.Int32
	xServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"errors":[{"code":187,"message":"Status is a duplicate."}]}`))
	}))
	defer xServer.Close()

	activation := time.Date(2026, 7, 27, 21, 0, 0, 0, time.UTC)
	worker, store := testWorker(t, nil, xServer, activation, 5)
	post := HVPost{ID: "post-1", Title: "Ship it", State: "visible", Score: 5, CreatedAt: activation.Add(time.Minute)}
	if err := worker.evaluate(context.Background(), post); err != nil {
		t.Fatal(err)
	}
	if err := worker.evaluate(context.Background(), post); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || store.state.Posts[post.ID].XPostID != duplicateXPostID {
		t.Fatalf("calls=%d state=%+v", calls.Load(), store.state)
	}
}

func TestWorkerReconcileScansPastOldPinnedPosts(t *testing.T) {
	activation := time.Date(2026, 7, 27, 21, 0, 0, 0, time.UTC)
	var listedPages atomic.Int32
	hvServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		listedPages.Add(1)
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page == 0 {
			fmt.Fprintf(w, `{"ok":true,"hasMore":true,"posts":[{"id":"old-pinned","title":"Old","state":"visible","score":99,"createdAt":%q}]}`, activation.Add(-time.Hour).Format(time.RFC3339))
			return
		}
		fmt.Fprintf(w, `{"ok":true,"hasMore":false,"posts":[{"id":"new-post","title":"New","state":"visible","score":5,"createdAt":%q}]}`, activation.Add(time.Minute).Format(time.RFC3339))
	}))
	defer hvServer.Close()

	var xCalls atomic.Int32
	xServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		xCalls.Add(1)
		_, _ = w.Write([]byte(`{"data":{"id":"x-new"}}`))
	}))
	defer xServer.Close()

	worker, store := testWorker(t, hvServer, xServer, activation, 5)
	if err := worker.reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if listedPages.Load() != 2 || xCalls.Load() != 1 || !store.isPublished("new-post") {
		t.Fatalf("pages=%d xCalls=%d state=%+v", listedPages.Load(), xCalls.Load(), store.state)
	}
}

func testWorker(t *testing.T, hvServer, xServer *httptest.Server, activation time.Time, threshold int) (*thresholdWorker, *stateStore) {
	t.Helper()
	store, err := openState(filepath.Join(t.TempDir(), "state.json"), "nouns.eth", activation)
	if err != nil {
		t.Fatal(err)
	}
	hvURL := "https://holders.vote"
	var hvHTTP *http.Client
	if hvServer != nil {
		hvURL, hvHTTP = hvServer.URL, hvServer.Client()
	}
	hv, err := newHVClient(hvURL, "hv_test", hvHTTP)
	if err != nil {
		t.Fatal(err)
	}
	xURL := "http://127.0.0.1:1"
	if xServer != nil {
		xURL = xServer.URL
	}
	return newThresholdWorker(hv, newXPublisher(xURL, "key", "secret", "token", "token-secret"), store, "nouns.eth", threshold), store
}
