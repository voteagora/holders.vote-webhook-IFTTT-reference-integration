package main

import (
	"testing"
	"time"
)

func TestVerifySignature(t *testing.T) {
	secret := "testsecret"
	timestamp := "1767225600"
	body := []byte(`{"event":"post","hello":"world"}`)
	good := computeSignature(timestamp, body, secret)

	tests := []struct {
		name      string
		timestamp string
		body      []byte
		sig       string
		secret    string
		want      bool
	}{
		{"valid", timestamp, body, good, secret, true},
		{"tampered timestamp", "1767225601", body, good, secret, false},
		{"tampered body", timestamp, append([]byte(" "), body...), good, secret, false},
		{"wrong secret", timestamp, body, good, "other", false},
		{"missing prefix", timestamp, body, good[len("sha256="):], secret, false},
		{"empty header", timestamp, body, "", secret, false},
		{"prefix only", timestamp, body, "sha256=", secret, false},
		{"not hex", timestamp, body, "sha256=zzzz", secret, false},
		{"uppercase prefix rejected", timestamp, body, "SHA256=" + good[len("sha256="):], secret, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := verifySignature(tc.timestamp, tc.body, tc.sig, tc.secret); got != tc.want {
				t.Errorf("verifySignature = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestComputeSignatureKnownVector(t *testing.T) {
	// Stable regression vector so we notice if the scheme ever changes.
	got := computeSignature("1767225600", []byte("hello"), "key")
	want := "sha256=1f9eef2fabea8969a4a117179b92abbcfcb5eab41715a201c9a99987790a1524"
	if got != want {
		t.Errorf("computeSignature = %s, want %s", got, want)
	}
}

func TestTimestampFresh(t *testing.T) {
	now := time.Unix(1_767_225_600, 0)
	tol := 300 * time.Second

	tests := []struct {
		name   string
		header string
		tol    time.Duration
		want   bool
	}{
		{"fresh", "1767225600", tol, true},
		{"within tolerance past", "1767225400", tol, true},
		{"too old", "1767225000", tol, false},
		{"too far future", "1767226000", tol, false},
		{"missing", "", tol, false},
		{"non-numeric", "abc", tol, false},
		{"disabled accepts anything", "1", 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := timestampFresh(tc.header, tc.tol, now); got != tc.want {
				t.Errorf("timestampFresh(%q) = %v, want %v", tc.header, got, tc.want)
			}
		})
	}
}
