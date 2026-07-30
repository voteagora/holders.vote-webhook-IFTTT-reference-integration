package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testSecret = "testsecret"
	voteBody   = `{"event":"vote","createdAt":"2026-07-27T21:05:00Z","community":{"namehash":"0xabc","ensName":"nouns.eth","chainId":1,"isIvotes":true},"data":{"communityId":"community-1","target":"post","targetId":"post-1","voter":{"address":"0x1234","ens":null},"direction":1,"snapshot":{"block":"100","balance":"1","votingPower":"1","isIvotes":true},"createdAt":"2026-07-27T21:05:00Z"}}`
)

func testHandlerServer(t *testing.T, capacity int) (*server, chan string, *stateStore) {
	t.Helper()
	store, err := openState(filepath.Join(t.TempDir(), "state.json"), "nouns.eth", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	queue := make(chan string, capacity)
	s := newServer(&Config{SigningSecret: testSecret, Community: "nouns.eth", TimestampTolerance: 5 * time.Minute}, queue, store)
	s.now = func() time.Time { return time.Unix(1_774_821_900, 0) }
	return s, queue, store
}

func signedVoteRequest(t *testing.T, body string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhooks/vote", strings.NewReader(body))
	req.Header.Set("X-HV-Event", "vote")
	timestamp := strconv.FormatInt(1_774_821_900, 10)
	req.Header.Set("X-HV-Timestamp", timestamp)
	req.Header.Set("X-HV-Signature", computeSignature(timestamp, []byte(body), testSecret))
	return req
}

func TestVoteWebhookSkipsDownvotes(t *testing.T) {
	s, queue, _ := testHandlerServer(t, 1)
	recorder := httptest.NewRecorder()
	body := strings.Replace(voteBody, `"direction":1`, `"direction":-1`, 1)
	s.routes().ServeHTTP(recorder, signedVoteRequest(t, body))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	select {
	case postID := <-queue:
		t.Fatalf("downvote enqueued post %q", postID)
	default:
	}
}

func TestVoteWebhookAcknowledgesAndEnqueuesPotentiallyIncreasingVotes(t *testing.T) {
	for _, direction := range []string{"1", "0"} {
		t.Run(direction, func(t *testing.T) {
			s, queue, _ := testHandlerServer(t, 1)
			recorder := httptest.NewRecorder()
			body := strings.Replace(voteBody, `"direction":1`, `"direction":`+direction, 1)
			s.routes().ServeHTTP(recorder, signedVoteRequest(t, body))

			if recorder.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			select {
			case postID := <-queue:
				if postID != "post-1" {
					t.Fatalf("post ID = %q", postID)
				}
			default:
				t.Fatal("post ID was not enqueued")
			}
		})
	}
}

func TestVoteWebhookRejectsInvalidRequests(t *testing.T) {
	for name, test := range map[string]struct {
		mutate func(*http.Request)
		want   int
	}{
		"signature":    {func(r *http.Request) { r.Header.Set("X-HV-Signature", "sha256=deadbeef") }, http.StatusUnauthorized},
		"header event": {func(r *http.Request) { r.Header.Set("X-HV-Event", "post") }, http.StatusBadRequest},
		"timestamp": {func(r *http.Request) {
			r.Header.Set("X-HV-Timestamp", "1")
			r.Header.Set("X-HV-Signature", computeSignature("1", []byte(voteBody), testSecret))
		}, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := testHandlerServer(t, 1)
			recorder := httptest.NewRecorder()
			req := signedVoteRequest(t, voteBody)
			test.mutate(req)
			s.routes().ServeHTTP(recorder, req)
			if recorder.Code != test.want {
				t.Fatalf("status=%d want=%d", recorder.Code, test.want)
			}
		})
	}
}

func TestVoteWebhookRejectsWrongCommunityOrDirection(t *testing.T) {
	for name, body := range map[string]string{
		"community": strings.Replace(voteBody, `"ensName":"nouns.eth"`, `"ensName":"other.eth"`, 1),
		"direction": strings.Replace(voteBody, `"direction":1`, `"direction":2`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			s, queue, _ := testHandlerServer(t, 1)
			recorder := httptest.NewRecorder()
			s.routes().ServeHTTP(recorder, signedVoteRequest(t, body))
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			select {
			case postID := <-queue:
				t.Fatalf("invalid event enqueued post %q", postID)
			default:
			}
		})
	}
}

func TestVoteWebhookRejectsMalformedOrWrongBodyEvent(t *testing.T) {
	for _, body := range []string{`{"event":`, strings.Replace(voteBody, `"event":"vote"`, `"event":"post"`, 1)} {
		s, _, _ := testHandlerServer(t, 1)
		recorder := httptest.NewRecorder()
		s.routes().ServeHTTP(recorder, signedVoteRequest(t, body))
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("body=%q status=%d", body, recorder.Code)
		}
	}
}

func TestVoteWebhookDoesNotBlockWhenQueueIsFull(t *testing.T) {
	s, queue, _ := testHandlerServer(t, 1)
	queue <- "already-full"
	recorder := httptest.NewRecorder()
	s.routes().ServeHTTP(recorder, signedVoteRequest(t, voteBody))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d", recorder.Code)
	}
}

func TestHealthReflectsStateStore(t *testing.T) {
	s, _, store := testHandlerServer(t, 1)
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	recorder := httptest.NewRecorder()
	s.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("healthy status=%d", recorder.Code)
	}
	store.ok.Store(false)
	recorder = httptest.NewRecorder()
	s.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("unhealthy status=%d", recorder.Code)
	}
}

func TestSignedVotePublishesAndReplayDoesNot(t *testing.T) {
	created := time.Date(2026, 7, 27, 21, 5, 0, 0, time.UTC)
	hvServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"ok":true,"post":{"id":"post-1","title":"Ship it","state":"visible","score":5,"createdAt":%q}}`, created.Format(time.RFC3339))
	}))
	defer hvServer.Close()
	var xCalls atomic.Int32
	xServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		xCalls.Add(1)
		_, _ = w.Write([]byte(`{"data":{"id":"x-1"}}`))
	}))
	defer xServer.Close()

	worker, store := testWorker(t, hvServer, xServer, created.Add(-time.Minute), 5)
	s, queue, _ := testHandlerServer(t, 2)
	s.state = store
	for range 2 {
		recorder := httptest.NewRecorder()
		s.routes().ServeHTTP(recorder, signedVoteRequest(t, voteBody))
		if recorder.Code != http.StatusOK {
			t.Fatalf("status=%d", recorder.Code)
		}
		if err := worker.evaluateID(context.Background(), <-queue); err != nil {
			t.Fatal(err)
		}
	}
	if xCalls.Load() != 1 || !store.isPublished("post-1") {
		t.Fatalf("xCalls=%d state=%+v", xCalls.Load(), store.state)
	}
}
