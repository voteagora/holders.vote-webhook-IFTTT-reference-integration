// Command holders.vote-twitter-reference-client publishes a holders.vote post
// to X once its authoritative raw net score reaches a configured threshold.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}
	state, err := openState(cfg.StatePath, cfg.Community, time.Now())
	if err != nil {
		log.Fatalf("state error: %v", err)
	}
	hv, err := newHVClient(cfg.BaseURL, cfg.APIKey, nil)
	if err != nil {
		log.Fatalf("holders.vote client error: %v", err)
	}
	publisher := newXPublisher(xCreatePostURL, cfg.XConsumerKey, cfg.XConsumerSecret, cfg.XAccessToken, cfg.XAccessTokenSecret)
	worker := newThresholdWorker(hv, publisher, state, cfg.Community, cfg.Threshold)
	queue := make(chan string, 64)
	workerCtx, cancelWorker := context.WithCancel(context.Background())
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.run(workerCtx, queue, cfg.ReconcileInterval)
	}()

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           newServer(cfg, queue, state).routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		log.Printf("listening addr=%s community=%s threshold=%d", cfg.Addr, cfg.Community, cfg.Threshold)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Println("shutting down")

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("HTTP shutdown failed: %v", err)
	}
	cancelWorker()
	select {
	case <-workerDone:
	case <-shutdownCtx.Done():
		log.Printf("worker shutdown timed out: %v", shutdownCtx.Err())
	}
}
