package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFormatXPostTruncatesUnicodeAndKeepsURL(t *testing.T) {
	for name, character := range map[string]string{"CJK": "界", "emoji": "😀"} {
		t.Run(name, func(t *testing.T) {
			url := "https://holders.vote/h/nouns.eth/p/post-1"
			text := formatXPost(strings.Repeat(character, 300), url)
			parts := strings.Split(text, "\n\n")
			if len(parts) != 2 || parts[1] != url {
				t.Fatalf("text = %q", text)
			}
			titleRunes := utf8.RuneCountInString(parts[0])
			if titleRunes > xTitleRunes || !strings.HasSuffix(parts[0], "…") {
				t.Fatalf("title length=%d title=%q", utf8.RuneCountInString(parts[0]), parts[0])
			}
			if weightedWorstCase := titleRunes*2 + 2 + 23; weightedWorstCase > 280 {
				t.Fatalf("worst-case weighted length=%d", weightedWorstCase)
			}
		})
	}
}

func TestXPublisherPostsAndReturnsID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.Header.Get("Content-Type"))
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "OAuth ") {
			t.Fatalf("Authorization = %q", r.Header.Get("Authorization"))
		}
		var body struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Text != "Ship it\n\nhttps://holders.vote/post" {
			t.Fatalf("text = %q", body.Text)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":"x-123","text":"Ship it"}}`))
	}))
	defer server.Close()

	publisher := newXPublisher(server.URL, "key", "secret", "token", "token-secret")
	id, err := publisher.publish(context.Background(), "Ship it\n\nhttps://holders.vote/post")
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if id != "x-123" {
		t.Fatalf("id = %q", id)
	}
}

func TestXPublisherRejectsBadResponses(t *testing.T) {
	for name, handler := range map[string]http.Handler{
		"non-2xx": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, strings.Repeat("x", 5000), http.StatusUnauthorized)
		}),
		"missing id": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"data":{}}`))
		}),
		"ordinary 403": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"errors":[{"code":226,"message":"automated request"}]}`))
		}),
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(handler)
			defer server.Close()
			publisher := newXPublisher(server.URL, "key", "secret", "token", "token-secret")
			_, err := publisher.publish(context.Background(), "hello")
			if err == nil || len(err.Error()) > 1200 {
				t.Fatalf("error length=%d error=%v", len(err.Error()), err)
			}
		})
	}
}

func TestXPublisherTreatsDuplicateAsSuccess(t *testing.T) {
	for name, body := range map[string]string{
		"code":   `{"errors":[{"code":187,"message":"Status is a duplicate."}]}`,
		"detail": `{"detail":"You are not allowed to create a Tweet with duplicate content."}`,
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(body))
			}))
			defer server.Close()

			id, err := newXPublisher(server.URL, "key", "secret", "token", "token-secret").publish(context.Background(), "hello")
			if err != nil || id != duplicateXPostID {
				t.Fatalf("id=%q err=%v", id, err)
			}
		})
	}
}
