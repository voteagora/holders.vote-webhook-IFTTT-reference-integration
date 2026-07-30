# holders.vote webhook IFTTT reference integration

A small reference consumer that posts a holders.vote post to X when its authoritative raw net
score reaches a configured threshold.

holders.vote remains an event source. This service owns the condition, action, reconciliation,
and deduplication—the same pattern can drive Slack messages, GitHub changes, Safe transactions,
or another consumer-owned action.

## Integration pattern

1. holders.vote sends a vote event to `POST /webhooks/vote`.
2. The receiver verifies the signed timestamp and exact raw body, checks the event's community,
   returns `200` immediately, and queues the post ID as a hint.
3. The worker reads `GET /api/v1/posts/{id}?weight=raw`; webhook events are never used to
   calculate the score.
4. When `score >= HV_THRESHOLD`, the worker posts the title and canonical URL to X once.
5. Startup and periodic reconciliation recover events missed while the consumer was offline.

This workflow could avoid `HV_API_KEY` by calculating net score from received vote events, at
the cost of persisting state and handling missed, duplicate, or out-of-order deliveries.

To build a different IFTTT workflow, keep the signed-webhook and authoritative-read pattern and
replace the threshold/action in [`worker.go`](./worker.go).

## Webhook verification

Configure the community's **Vote** webhook as:

```text
https://your-service.example/webhooks/vote
```

Verify `X-HV-Signature` against the exact bytes received:

```text
sha256=HMAC-SHA256(HV_SIGNING_SECRET, X-HV-Timestamp + "." + rawBody)
```

Also require `X-HV-Event: vote` and reject timestamps outside your accepted clock-skew window.
The canonical API and webhook contract is at <https://holders.vote/openapi.yaml>.

## Setup

You need:

- a holders.vote API key with `read` scope;
- the community webhook signing secret; and
- an X app with write access, OAuth 1.0a user credentials, and API credits.

```sh
cp .env.example .env
chmod 600 .env
# fill in .env

set -a
. ./.env
set +a
go run .
```

Required configuration:

```text
HV_SIGNING_SECRET  HV_API_KEY  HV_COMMUNITY  HV_THRESHOLD
X_CONSUMER_KEY     X_CONSUMER_SECRET
X_ACCESS_TOKEN     X_ACCESS_TOKEN_SECRET
```

Optional HTTP, reconciliation, and state settings are documented in [`.env.example`](./.env.example).
Run one replica with persistent storage at `STATE_PATH`. The first start records an activation
time, so older posts are not published retroactively.

## Local webhook and checks

With the service running, set `data.targetId` in `sample/vote.json` to a recent post ID and run:

```sh
cd sample
./sign.sh vote vote.json
```

```sh
go vet ./...
go test ./...
go test -race ./...
```

Tests use local HTTP servers and never call holders.vote or X. Failed reads and definite X errors
retry on later reconciliation. A network timeout after X accepts a post remains an unavoidable
small duplicate window; an explicit duplicate-content response is recorded as complete.
