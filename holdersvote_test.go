package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHVClientGetAndListPosts(t *testing.T) {
	createdAt := "2026-07-27T21:05:00Z"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer hv_test" {
			t.Fatalf("Authorization = %q", got)
		}
		switch r.URL.Path {
		case "/api/v1/posts/post-1":
			if r.URL.Query().Get("weight") != "raw" {
				t.Fatalf("weight = %q", r.URL.Query().Get("weight"))
			}
			fmt.Fprintf(w, `{"ok":true,"post":{"id":"post-1","title":"Ship it","state":"visible","score":5,"createdAt":%q}}`, createdAt)
		case "/api/v1/posts":
			query := r.URL.Query()
			if query.Get("community") != "nouns.eth" || query.Get("weight") != "raw" || query.Get("reveal") != "1" || query.Get("sort") != "new" || query.Get("page") != "2" {
				t.Fatalf("unexpected query: %s", r.URL.RawQuery)
			}
			fmt.Fprintf(w, `{"ok":true,"hasMore":true,"posts":[{"id":"post-1","title":"Ship it","state":"visible","score":5,"createdAt":%q}]}`, createdAt)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := newHVClient(server.URL, "hv_test", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	post, err := client.getPost(context.Background(), "post-1")
	if err != nil {
		t.Fatalf("getPost: %v", err)
	}
	if post.ID != "post-1" || post.Score != 5 || post.Title != "Ship it" {
		t.Fatalf("post = %+v", post)
	}
	posts, hasMore, err := client.listPosts(context.Background(), "nouns.eth", 2)
	if err != nil {
		t.Fatalf("listPosts: %v", err)
	}
	if !hasMore || len(posts) != 1 || posts[0].ID != "post-1" {
		t.Fatalf("posts=%+v hasMore=%v", posts, hasMore)
	}
	if !posts[0].CreatedAt.Equal(time.Date(2026, 7, 27, 21, 5, 0, 0, time.UTC)) {
		t.Fatalf("CreatedAt = %v", posts[0].CreatedAt)
	}
}

func TestHVClientDecodesDeletedPost(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"post":{"id":"post-1","title":null,"state":"visible","score":5,"createdAt":"2026-07-27T21:05:00Z","deletedAt":"2026-07-27T21:06:00Z"}}`))
	}))
	defer server.Close()
	client, err := newHVClient(server.URL, "hv_test", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	post, err := client.getPost(context.Background(), "post-1")
	if err != nil {
		t.Fatal(err)
	}
	if post.Title != "" || post.DeletedAt == nil {
		t.Fatalf("post = %+v", post)
	}
}

func TestHVClientTreatsMissingPostAsIneligible(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	client, err := newHVClient(server.URL, "hv_test", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	post, err := client.getPost(context.Background(), "missing")
	if err != nil || post != nil {
		t.Fatalf("post=%+v err=%v", post, err)
	}
}

func TestHVClientCapsErrorBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, strings.Repeat("x", 5000), http.StatusBadGateway)
	}))
	defer server.Close()
	client, err := newHVClient(server.URL, "hv_test", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.getPost(context.Background(), "post-1")
	if err == nil || len(err.Error()) > 1200 {
		t.Fatalf("error length=%d error=%v", len(err.Error()), err)
	}
}
