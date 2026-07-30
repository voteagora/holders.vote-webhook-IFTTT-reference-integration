package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

const signaturePrefix = "sha256="

// verifySignature reports whether sigHeader is a valid X-HV-Signature for the
// timestamp and body under secret. The comparison is constant time.
//
// It is critical that body is the exact bytes received on the wire — never a
// re-marshaled struct — since any whitespace or key-ordering change alters the
// HMAC.
func verifySignature(timestamp string, body []byte, sigHeader, secret string) bool {
	got, ok := strings.CutPrefix(sigHeader, signaturePrefix)
	if !ok || got == "" {
		return false
	}
	gotBytes, err := hex.DecodeString(got)
	if err != nil {
		return false
	}

	return hmac.Equal(gotBytes, signature(timestamp, body, secret))
}

// computeSignature returns the X-HV-Signature header value for body under
// secret. Used by tests and the sample signing helper; the server only ever
// verifies.
func computeSignature(timestamp string, body []byte, secret string) string {
	return signaturePrefix + hex.EncodeToString(signature(timestamp, body, secret))
}

func signature(timestamp string, body []byte, secret string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)
	return mac.Sum(nil)
}

// timestampFresh reports whether the X-HV-Timestamp header (unix seconds) is
// present and within tolerance of now. A tolerance of zero disables the check
// and always returns true. Future-dated timestamps beyond tolerance are also
// rejected to guard against clock-skew abuse.
func timestampFresh(header string, tolerance time.Duration, now time.Time) bool {
	if tolerance <= 0 {
		return true
	}
	secs, err := strconv.ParseInt(strings.TrimSpace(header), 10, 64)
	if err != nil {
		return false
	}
	delta := now.Sub(time.Unix(secs, 0))
	if delta < 0 {
		delta = -delta
	}
	return delta <= tolerance
}
