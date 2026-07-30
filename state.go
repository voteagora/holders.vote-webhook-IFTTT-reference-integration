package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

const stateVersion = 1

type State struct {
	Version     int                      `json:"version"`
	Community   string                   `json:"community"`
	ActivatedAt time.Time                `json:"activatedAt"`
	Posts       map[string]PublishedPost `json:"posts"`
}

type PublishedPost struct {
	XPostID  string    `json:"xPostId"`
	PostedAt time.Time `json:"postedAt"`
}

type stateStore struct {
	path  string
	state State
	ok    atomic.Bool
}

func openState(path, community string, now time.Time) (*stateStore, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("state path cannot be empty")
	}
	community = strings.ToLower(strings.TrimSpace(community))
	if community == "" {
		return nil, fmt.Errorf("state community cannot be empty")
	}

	store := &stateStore{path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, fmt.Errorf("read state: %w", err)
		}
		store.state = State{
			Version:     stateVersion,
			Community:   community,
			ActivatedAt: now.UTC(),
			Posts:       make(map[string]PublishedPost),
		}
		if err := persistState(path, store.state); err != nil {
			return nil, fmt.Errorf("initialize state: %w", err)
		}
		store.ok.Store(true)
		return store, nil
	}

	if err := json.Unmarshal(data, &store.state); err != nil {
		return nil, fmt.Errorf("decode state: %w", err)
	}
	if store.state.Version != stateVersion {
		return nil, fmt.Errorf("unsupported state version %d", store.state.Version)
	}
	if store.state.ActivatedAt.IsZero() {
		return nil, fmt.Errorf("state activation time is missing")
	}
	if store.state.Posts == nil {
		store.state.Posts = make(map[string]PublishedPost)
	}
	if store.state.Community == "" {
		store.state.Community = community
		if err := persistState(path, store.state); err != nil {
			return nil, fmt.Errorf("bind legacy state to community: %w", err)
		}
	} else if store.state.Community != community {
		return nil, fmt.Errorf("state belongs to community %q, not %q", store.state.Community, community)
	}
	store.ok.Store(true)
	return store, nil
}

func (s *stateStore) isPublished(postID string) bool {
	_, exists := s.state.Posts[postID]
	return exists
}

func (s *stateStore) healthy() bool {
	return s.ok.Load()
}

func (s *stateStore) record(postID, xPostID string, postedAt time.Time) error {
	if !s.healthy() {
		return fmt.Errorf("state store is unhealthy")
	}
	if postID == "" || xPostID == "" {
		return fmt.Errorf("post IDs cannot be empty")
	}

	next := s.state
	next.Posts = make(map[string]PublishedPost, len(s.state.Posts)+1)
	for id, post := range s.state.Posts {
		next.Posts[id] = post
	}
	next.Posts[postID] = PublishedPost{XPostID: xPostID, PostedAt: postedAt.UTC()}
	if err := persistState(s.path, next); err != nil {
		s.ok.Store(false)
		return err
	}
	s.state = next
	return nil
}

func persistState(path string, state State) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return fmt.Errorf("create temporary state: %w", err)
	}
	name := tmp.Name()
	defer os.Remove(name)
	defer tmp.Close()

	if err := tmp.Chmod(0o600); err != nil {
		return fmt.Errorf("secure temporary state: %w", err)
	}
	encoder := json.NewEncoder(tmp)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(state); err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close state: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("replace state: %w", err)
	}
	return nil
}
