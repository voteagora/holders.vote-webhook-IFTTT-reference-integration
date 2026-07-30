package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
)

type thresholdWorker struct {
	hv        *hvClient
	x         *xPublisher
	state     *stateStore
	community string
	threshold int
	now       func() time.Time
}

func newThresholdWorker(hv *hvClient, x *xPublisher, state *stateStore, community string, threshold int) *thresholdWorker {
	return &thresholdWorker{
		hv:        hv,
		x:         x,
		state:     state,
		community: community,
		threshold: threshold,
		now:       time.Now,
	}
}

func (w *thresholdWorker) evaluateID(ctx context.Context, postID string) error {
	post, err := w.hv.getPost(ctx, postID)
	if err != nil {
		return err
	}
	if post == nil {
		return nil
	}
	return w.evaluate(ctx, *post)
}

func (w *thresholdWorker) evaluate(ctx context.Context, post HVPost) error {
	if !w.state.healthy() {
		return fmt.Errorf("state store is unhealthy")
	}
	if post.ID == "" ||
		strings.TrimSpace(post.Title) == "" ||
		post.CreatedAt.IsZero() ||
		post.DeletedAt != nil ||
		post.State != "visible" ||
		post.CreatedAt.Before(w.state.state.ActivatedAt) ||
		post.Score < w.threshold ||
		w.state.isPublished(post.ID) {
		return nil
	}

	canonicalURL := w.hv.postURL(w.community, post.ID)
	xPostID, err := w.x.publish(ctx, formatXPost(post.Title, canonicalURL))
	if err != nil {
		return fmt.Errorf("publish post %s: %w", post.ID, err)
	}
	if err := w.state.record(post.ID, xPostID, w.now()); err != nil {
		return fmt.Errorf("persist published post %s: %w", post.ID, err)
	}
	log.Printf("published community=%s post=%s score=%d x_post=%s", w.community, post.ID, post.Score, xPostID)
	return nil
}

func (w *thresholdWorker) reconcile(ctx context.Context) error {
	// ponytail: full scan because pinned posts break a created-at page boundary;
	// add a server-side created-after filter only if this becomes measurably hot.
	for page := 0; ; page++ {
		posts, hasMore, err := w.hv.listPosts(ctx, w.community, page)
		if err != nil {
			return err
		}
		for _, post := range posts {
			if err := w.evaluate(ctx, post); err != nil {
				log.Printf("reconcile failed community=%s post=%s error=%v", w.community, post.ID, err)
			}
		}
		if !hasMore || len(posts) == 0 {
			return nil
		}
	}
}

func (w *thresholdWorker) run(ctx context.Context, queue <-chan string, interval time.Duration) {
	if err := w.reconcile(ctx); err != nil && ctx.Err() == nil {
		log.Printf("startup reconciliation failed community=%s error=%v", w.community, err)
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case postID := <-queue:
			if err := w.evaluateID(ctx, postID); err != nil && ctx.Err() == nil {
				log.Printf("webhook evaluation failed community=%s post=%s error=%v", w.community, postID, err)
			}
		case <-ticker.C:
			if err := w.reconcile(ctx); err != nil && ctx.Err() == nil {
				log.Printf("reconciliation failed community=%s error=%v", w.community, err)
			}
		}
	}
}
