package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"time"
)

const maxBodyBytes = 1 << 20

type server struct {
	cfg   *Config
	queue chan<- string
	state *stateStore
	now   func() time.Time
}

func newServer(cfg *Config, queue chan<- string, state *stateStore) *server {
	return &server{cfg: cfg, queue: queue, state: state, now: time.Now}
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /webhooks/vote", s.handleVote)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		if !s.state.healthy() {
			http.Error(w, "unhealthy", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	})
	return mux
}

func (s *server) handleVote(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		http.Error(w, "body too large or unreadable", http.StatusBadRequest)
		return
	}
	timestamp := r.Header.Get("X-HV-Timestamp")
	if !verifySignature(timestamp, body, r.Header.Get("X-HV-Signature"), s.cfg.SigningSecret) {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	if r.Header.Get("X-HV-Event") != "vote" {
		http.Error(w, "event type mismatch", http.StatusBadRequest)
		return
	}
	if !timestampFresh(timestamp, s.cfg.TimestampTolerance, s.now()) {
		http.Error(w, "stale or missing timestamp", http.StatusBadRequest)
		return
	}

	var event VoteEvent
	if err := json.Unmarshal(body, &event); err != nil || event.Event != "vote" {
		http.Error(w, "malformed event body", http.StatusBadRequest)
		return
	}
	if event.Community.ENSName != s.cfg.Community {
		http.Error(w, "community mismatch", http.StatusBadRequest)
		return
	}
	if event.Data.Direction < -1 || event.Data.Direction > 1 {
		http.Error(w, "invalid vote direction", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok")

	// Direction 0 can remove a prior downvote and raise the net score.
	if event.Data.Target != "post" || event.Data.TargetID == "" || event.Data.Direction == -1 {
		return
	}
	select {
	case s.queue <- event.Data.TargetID:
	default:
		log.Printf("webhook hint dropped community=%s post=%s reason=queue_full", event.Community.ENSName, event.Data.TargetID)
	}
}
