package main

import (
	"strings"
	"testing"
	"time"
)

func setRequiredEnv(t *testing.T) {
	t.Helper()
	for key, value := range map[string]string{
		"HV_SIGNING_SECRET":     "whsec_test",
		"HV_API_KEY":            "hv_test",
		"HV_COMMUNITY":          "nouns.eth",
		"HV_THRESHOLD":          "5",
		"X_CONSUMER_KEY":        "consumer-key",
		"X_CONSUMER_SECRET":     "consumer-secret",
		"X_ACCESS_TOKEN":        "access-token",
		"X_ACCESS_TOKEN_SECRET": "access-token-secret",
	} {
		t.Setenv(key, value)
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("HV_COMMUNITY", " NOUNS.ETH ")

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.Threshold != 5 || cfg.Community != "nouns.eth" {
		t.Fatalf("unexpected rule config: %+v", cfg)
	}
	if cfg.Addr != ":8080" || cfg.BaseURL != "https://holders.vote" {
		t.Fatalf("unexpected HTTP config: %+v", cfg)
	}
	if cfg.TimestampTolerance != 5*time.Minute || cfg.ReconcileInterval != 5*time.Minute {
		t.Fatalf("unexpected durations: %+v", cfg)
	}
	if cfg.StatePath != "./data/state.json" {
		t.Fatalf("StatePath = %q", cfg.StatePath)
	}
}

func TestLoadConfigRequiresEverySecret(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("X_ACCESS_TOKEN_SECRET", "")

	_, err := loadConfig()
	if err == nil || !strings.Contains(err.Error(), "X_ACCESS_TOKEN_SECRET") {
		t.Fatalf("error = %v", err)
	}
}

func TestLoadConfigRejectsInvalidThreshold(t *testing.T) {
	for _, value := range []string{"0", "-1", "1.5", "many"} {
		t.Run(value, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv("HV_THRESHOLD", value)
			if _, err := loadConfig(); err == nil {
				t.Fatalf("HV_THRESHOLD=%q accepted", value)
			}
		})
	}
}

func TestLoadConfigOverrides(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("PORT", "9090")
	t.Setenv("HV_BASE_URL", "https://staging.holders.vote/")
	t.Setenv("HV_TIMESTAMP_TOLERANCE", "30")
	t.Setenv("HV_RECONCILE_INTERVAL", "45s")
	t.Setenv("STATE_PATH", "/data/twitter-state.json")

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.Addr != ":9090" || cfg.BaseURL != "https://staging.holders.vote" {
		t.Fatalf("unexpected HTTP config: %+v", cfg)
	}
	if cfg.TimestampTolerance != 30*time.Second || cfg.ReconcileInterval != 45*time.Second {
		t.Fatalf("unexpected durations: %+v", cfg)
	}
	if cfg.StatePath != "/data/twitter-state.json" {
		t.Fatalf("StatePath = %q", cfg.StatePath)
	}
}
