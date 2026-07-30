package main

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is one community, one threshold, and one X account.
type Config struct {
	SigningSecret      string
	APIKey             string
	Community          string
	Threshold          int
	XConsumerKey       string
	XConsumerSecret    string
	XAccessToken       string
	XAccessTokenSecret string

	Addr               string
	BaseURL            string
	TimestampTolerance time.Duration
	ReconcileInterval  time.Duration
	StatePath          string
}

func loadConfig() (*Config, error) {
	cfg := &Config{
		SigningSecret:      os.Getenv("HV_SIGNING_SECRET"),
		APIKey:             os.Getenv("HV_API_KEY"),
		Community:          strings.ToLower(strings.TrimSpace(os.Getenv("HV_COMMUNITY"))),
		XConsumerKey:       os.Getenv("X_CONSUMER_KEY"),
		XConsumerSecret:    os.Getenv("X_CONSUMER_SECRET"),
		XAccessToken:       os.Getenv("X_ACCESS_TOKEN"),
		XAccessTokenSecret: os.Getenv("X_ACCESS_TOKEN_SECRET"),
		BaseURL:            strings.TrimRight(getenvDefault("HV_BASE_URL", "https://holders.vote"), "/"),
		StatePath:          strings.TrimSpace(getenvDefault("STATE_PATH", "./data/state.json")),
	}

	required := []struct {
		key   string
		value string
	}{
		{"HV_SIGNING_SECRET", cfg.SigningSecret},
		{"HV_API_KEY", cfg.APIKey},
		{"HV_COMMUNITY", cfg.Community},
		{"X_CONSUMER_KEY", cfg.XConsumerKey},
		{"X_CONSUMER_SECRET", cfg.XConsumerSecret},
		{"X_ACCESS_TOKEN", cfg.XAccessToken},
		{"X_ACCESS_TOKEN_SECRET", cfg.XAccessTokenSecret},
	}
	var missing []string
	for _, item := range required {
		if item.value == "" {
			missing = append(missing, item.key)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required environment variable(s): %s", strings.Join(missing, ", "))
	}

	threshold, err := strconv.Atoi(strings.TrimSpace(os.Getenv("HV_THRESHOLD")))
	if err != nil || threshold <= 0 {
		return nil, fmt.Errorf("HV_THRESHOLD must be a positive integer")
	}
	cfg.Threshold = threshold

	port := getenvDefault("PORT", "8080")
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return nil, fmt.Errorf("PORT must be a number from 1 to 65535, got %q", port)
	}
	cfg.Addr = ":" + port

	base, err := url.Parse(cfg.BaseURL)
	if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") || base.User != nil {
		return nil, fmt.Errorf("HV_BASE_URL must be an HTTP(S) origin")
	}

	tolerance, err := strconv.Atoi(getenvDefault("HV_TIMESTAMP_TOLERANCE", "300"))
	if err != nil || tolerance < 0 {
		return nil, fmt.Errorf("HV_TIMESTAMP_TOLERANCE must be a non-negative number of seconds")
	}
	cfg.TimestampTolerance = time.Duration(tolerance) * time.Second

	cfg.ReconcileInterval, err = time.ParseDuration(getenvDefault("HV_RECONCILE_INTERVAL", "5m"))
	if err != nil || cfg.ReconcileInterval <= 0 {
		return nil, fmt.Errorf("HV_RECONCILE_INTERVAL must be a positive duration")
	}
	if cfg.StatePath == "" {
		return nil, fmt.Errorf("STATE_PATH cannot be empty")
	}

	return cfg, nil
}

func getenvDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
