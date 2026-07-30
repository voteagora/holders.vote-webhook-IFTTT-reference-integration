package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/dghubble/oauth1"
)

const (
	xCreatePostURL   = "https://api.x.com/2/tweets"
	xTitleRunes      = 125
	duplicateXPostID = "unknown:duplicate-content"
)

type xPublisher struct {
	endpoint string
	http     *http.Client
}

func newXPublisher(endpoint, consumerKey, consumerSecret, accessToken, accessTokenSecret string) *xPublisher {
	config := oauth1.NewConfig(consumerKey, consumerSecret)
	token := oauth1.NewToken(accessToken, accessTokenSecret)
	client := config.Client(context.Background(), token)
	client.Timeout = 10 * time.Second
	return &xPublisher{endpoint: endpoint, http: client}
}

func formatXPost(title, canonicalURL string) string {
	title = strings.TrimSpace(title)
	runes := []rune(title)
	if len(runes) > xTitleRunes {
		title = strings.TrimSpace(string(runes[:xTitleRunes-1])) + "…"
	}
	if title == "" {
		return canonicalURL
	}
	return title + "\n\n" + canonicalURL
}

func (p *xPublisher) publish(ctx context.Context, text string) (string, error) {
	payload, err := json.Marshal(struct {
		Text string `json:"text"`
	}{Text: text})
	if err != nil {
		return "", fmt.Errorf("encode X post: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("build X request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	res, err := p.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("X request: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		body := readCapped(res.Body)
		if res.StatusCode == http.StatusForbidden && isDuplicateXResponse(body) {
			return duplicateXPostID, nil
		}
		return "", fmt.Errorf("X returned %d: %s", res.StatusCode, body)
	}
	var response struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&response); err != nil {
		return "", fmt.Errorf("decode X response: %w", err)
	}
	if response.Data.ID == "" {
		return "", fmt.Errorf("X response did not include a post ID")
	}
	return response.Data.ID, nil
}

func isDuplicateXResponse(body string) bool {
	var response struct {
		Code   int    `json:"code"`
		Detail string `json:"detail"`
		Errors []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal([]byte(body), &response) != nil {
		return false
	}
	if response.Code == 187 {
		return true
	}
	messages := []string{response.Detail}
	for _, item := range response.Errors {
		if item.Code == 187 {
			return true
		}
		messages = append(messages, item.Message)
	}
	for _, message := range messages {
		message = strings.ToLower(message)
		if strings.Contains(message, "duplicate content") || strings.Contains(message, "status is a duplicate") {
			return true
		}
	}
	return false
}
