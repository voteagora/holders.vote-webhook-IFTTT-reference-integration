#!/usr/bin/env bash
#
# sign.sh — sign a sample webhook body the way holders.vote does and deliver it
# to a locally running receiver. Useful for exercising the client end to end.
#
# Usage:
#   HV_SIGNING_SECRET=... ./sign.sh <event> <json-file> [target-url]
#
#   event       vote                           (sets the X-HV-Event header)
#   json-file   path to the JSON body          (e.g. vote.json)
#   target-url  receiver URL                    (default: http://localhost:8080/webhooks/<event>)
#
# The X-HV-Signature is HMAC-SHA256(secret, TIMESTAMP + "." + RAW BODY BYTES)
# as lowercase hex, computed over the exact timestamp and bytes sent below.
#
# Examples:
#   HV_SIGNING_SECRET=testsecret ./sign.sh vote vote.json
set -euo pipefail

event="${1:?usage: ./sign.sh <event> <json-file> [target-url]}"
file="${2:?usage: ./sign.sh <event> <json-file> [target-url]}"
url="${3:-http://localhost:8080/webhooks/${event}}"
secret="${HV_SIGNING_SECRET:?set HV_SIGNING_SECRET in the environment}"

if [[ ! -f "$file" ]]; then
  echo "no such file: $file" >&2
  exit 1
fi

ts="$(date +%s)"
# Lowercase hex HMAC-SHA256 over timestamp + "." + raw file bytes.
hex="$({ printf '%s.' "$ts"; cat "$file"; } | openssl dgst -sha256 -hmac "$secret" -r | cut -d' ' -f1)"
sig="sha256=${hex}"

echo "→ POST $url"
echo "  X-HV-Event: $event"
echo "  X-HV-Signature: $sig"
echo "  X-HV-Timestamp: $ts"
echo

curl -sS -X POST "$url" \
  -H "Content-Type: application/json" \
  -H "X-HV-Event: ${event}" \
  -H "X-HV-Signature: ${sig}" \
  -H "X-HV-Timestamp: ${ts}" \
  --data-binary "@${file}"
echo
