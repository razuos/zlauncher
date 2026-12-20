package modrinth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const DefaultBaseURL = "https://api.modrinth.com/v2"

var ErrNotFound = errors.New("modrinth: not found")

// StatusError is returned for non-2xx responses other than 404.
type StatusError struct{ Code int }

func (e *StatusError) Error() string { return "modrinth: HTTP " + strconv.Itoa(e.Code) }

type Client struct {
	HTTP      *http.Client
	BaseURL   string
	UserAgent string
}

func New(userAgent string) *Client {
	return &Client{
		HTTP:      &http.Client{Timeout: 30 * time.Second},
		BaseURL:   DefaultBaseURL,
		UserAgent: userAgent,
	}
}

func (c *Client) Search(ctx context.Context, query string, facets [][]string, limit int) ([]SearchHit, error) {
	q := url.Values{}
	q.Set("query", query)
	if len(facets) > 0 {
		q.Set("facets", mustJSON(facets))
	}
	q.Set("limit", strconv.Itoa(limit))
	var out struct {
		Hits []SearchHit `json:"hits"`
	}
	if err := c.do(ctx, http.MethodGet, "/search", q, nil, &out); err != nil {
		return nil, err
	}
	return out.Hits, nil
}

func (c *Client) ProjectVersions(ctx context.Context, projectID string, loaders, gameVersions []string) ([]Version, error) {
	q := url.Values{}
	if loaders != nil {
		q.Set("loaders", mustJSON(loaders))
	}
	if gameVersions != nil {
		q.Set("game_versions", mustJSON(gameVersions))
	}
	q.Set("include_changelog", "false")
	var out []Version
	if err := c.do(ctx, http.MethodGet, "/project/"+url.PathEscape(projectID)+"/version", q, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) Version(ctx context.Context, id string) (*Version, error) {
	var out Version
	if err := c.do(ctx, http.MethodGet, "/version/"+url.PathEscape(id), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) VersionsByHashes(ctx context.Context, sha1s []string) (map[string]Version, error) {
	if len(sha1s) == 0 {
		return map[string]Version{}, nil
	}
	body := map[string]any{"hashes": sha1s, "algorithm": "sha1"}
	out := map[string]Version{}
	if err := c.do(ctx, http.MethodPost, "/version_files", nil, body, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) Projects(ctx context.Context, ids []string) ([]Project, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	q := url.Values{}
	q.Set("ids", mustJSON(ids))
	var out []Project
	if err := c.do(ctx, http.MethodGet, "/projects", q, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	u := c.BaseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reqBody = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reqBody)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &StatusError{Code: resp.StatusCode}
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("modrinth: decode response: %w", err)
	}
	return nil
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v) // only []string / [][]string / map inputs: cannot fail
	return string(b)
}
