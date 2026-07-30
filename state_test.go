package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenStateCreatesAndReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "state.json")
	now := time.Date(2026, 7, 27, 21, 0, 0, 0, time.UTC)

	store, err := openState(path, "nouns.eth", now)
	if err != nil {
		t.Fatalf("openState: %v", err)
	}
	if store.state.Version != 1 || store.state.Community != "nouns.eth" || !store.state.ActivatedAt.Equal(now) {
		t.Fatalf("unexpected initial state: %+v", store.state)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("initial state was not persisted: %v", err)
	}

	postedAt := now.Add(time.Minute)
	if err := store.record("post-1", "x-1", postedAt); err != nil {
		t.Fatalf("record: %v", err)
	}
	reloaded, err := openState(path, "nouns.eth", now.Add(time.Hour))
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !reloaded.state.ActivatedAt.Equal(now) || !reloaded.isPublished("post-1") {
		t.Fatalf("state did not survive reload: %+v", reloaded.state)
	}
	if got := reloaded.state.Posts["post-1"]; got.XPostID != "x-1" || !got.PostedAt.Equal(postedAt) {
		t.Fatalf("published post = %+v", got)
	}
}

func TestOpenStateRejectsMalformedOrUnsupportedState(t *testing.T) {
	for name, body := range map[string]string{
		"malformed":    "{",
		"wrongVersion": `{"version":2,"activatedAt":"2026-07-27T21:00:00Z","posts":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := openState(path, "nouns.eth", time.Now()); err == nil {
				t.Fatal("invalid state accepted")
			}
		})
	}
}

func TestStateWriteFailureMarksStoreUnhealthy(t *testing.T) {
	store, err := openState(filepath.Join(t.TempDir(), "state.json"), "nouns.eth", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	store.path = t.TempDir() // rename onto an existing directory must fail

	if err := store.record("post-1", "x-1", time.Now()); err == nil {
		t.Fatal("record unexpectedly succeeded")
	}
	if store.healthy() {
		t.Fatal("store remained healthy after a persistence failure")
	}
	if store.isPublished("post-1") {
		t.Fatal("failed write mutated process-visible state")
	}
}

func TestOpenStateBindsLegacyStateAndRejectsCommunityChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	legacy := `{"version":1,"activatedAt":"2026-07-27T21:00:00Z","posts":{"post-1":{"xPostId":"x-1","postedAt":"2026-07-27T21:05:00Z"}}}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := openState(path, "NOUNS.ETH", time.Now())
	if err != nil {
		t.Fatalf("bind legacy state: %v", err)
	}
	if store.state.Community != "nouns.eth" || !store.isPublished("post-1") {
		t.Fatalf("state = %+v", store.state)
	}
	if _, err := openState(path, "optimism.eth", time.Now()); err == nil {
		t.Fatal("community mismatch was accepted")
	}
}
