package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxErrorBodyBytes = 1024

type HVPost struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	State     string     `json:"state"`
	Score     int        `json:"score"`
	CreatedAt time.Time  `json:"createdAt"`
	DeletedAt *time.Time `json:"deletedAt"`
}

type hvClient struct {
	baseURL *url.URL
	apiKey  string
	http    *http.Client
}

func newHVClient(baseURL, apiKey string, client *http.Client) (*hvClient, error) {
	base, err := url.Parse(baseURL)
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return nil, fmt.Errorf("invalid holders.vote base URL")
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &hvClient{baseURL: base, apiKey: apiKey, http: client}, nil
}

func (c *hvClient) getPost(ctx context.Context, postID string) (*HVPost, error) {
	endpoint := c.baseURL.JoinPath("api", "v1", "posts", postID)
	query := endpoint.Query()
	query.Set("weight", "raw")
	endpoint.RawQuery = query.Encode()

	var response struct {
		Post HVPost `json:"post"`
	}
	status, err := c.getJSON(ctx, endpoint, &response)
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &response.Post, nil
}

func (c *hvClient) listPosts(ctx context.Context, community string, page int) ([]HVPost, bool, error) {
	endpoint := c.baseURL.JoinPath("api", "v1", "posts")
	query := endpoint.Query()
	query.Set("community", community)
	query.Set("weight", "raw")
	query.Set("reveal", "1")
	query.Set("sort", "new")
	query.Set("page", strconv.Itoa(page))
	endpoint.RawQuery = query.Encode()

	var response struct {
		Posts   []HVPost `json:"posts"`
		HasMore bool     `json:"hasMore"`
	}
	_, err := c.getJSON(ctx, endpoint, &response)
	return response.Posts, response.HasMore, err
}

func (c *hvClient) postURL(community, postID string) string {
	return c.baseURL.JoinPath("h", community, "p", postID).String()
}

func (c *hvClient) getJSON(ctx context.Context, endpoint *url.URL, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return 0, fmt.Errorf("build holders.vote request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "application/json")

	res, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("holders.vote request: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return res.StatusCode, fmt.Errorf("holders.vote returned %d: %s", res.StatusCode, readCapped(res.Body))
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out); err != nil {
		return res.StatusCode, fmt.Errorf("decode holders.vote response: %w", err)
	}
	return res.StatusCode, nil
}

func readCapped(reader io.Reader) string {
	data, _ := io.ReadAll(io.LimitReader(reader, maxErrorBodyBytes))
	return strings.TrimSpace(string(data))
}
