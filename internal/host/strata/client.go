// Package strata is the HTTP client for a Strata-owned API-only host.
package strata

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/host"
)

// Client talks to a Strata host at BaseURL (e.g. http://127.0.0.1:7420).
type Client struct {
	Base   string
	HTTP   *http.Client
	kind   host.ProviderKind
}

// New returns a client for baseURL (trailing slash optional).
func New(baseURL string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return &Client{
		Base: baseURL,
		HTTP: &http.Client{Timeout: 30 * time.Second},
		kind: host.KindStrata,
	}
}

func (c *Client) Kind() host.ProviderKind { return c.kind }
func (c *Client) BaseURL() string         { return c.Base }

func (c *Client) SignIn(ctx context.Context, creds host.Credentials) (string, host.User, error) {
	if creds.Token != "" {
		u, err := c.WhoAmI(ctx, creds.Token)
		return creds.Token, u, err
	}
	body, _ := json.Marshal(map[string]string{
		"username": creds.Username,
		"password": creds.Password,
	})
	var resp struct {
		Token string    `json:"token"`
		User  host.User `json:"user"`
	}
	if err := c.do(ctx, http.MethodPost, "/v1/auth/login", "", body, &resp); err != nil {
		return "", host.User{}, err
	}
	if resp.Token == "" {
		return "", host.User{}, fmt.Errorf("host login: empty token")
	}
	return resp.Token, resp.User, nil
}

func (c *Client) WhoAmI(ctx context.Context, token string) (host.User, error) {
	var u host.User
	if err := c.do(ctx, http.MethodGet, "/v1/me", token, nil, &u); err != nil {
		return host.User{}, err
	}
	return u, nil
}

func (c *Client) ListProjects(ctx context.Context, token string) ([]host.Project, error) {
	var out struct {
		Projects []host.Project `json:"projects"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/projects", token, nil, &out); err != nil {
		return nil, err
	}
	if out.Projects == nil {
		return []host.Project{}, nil
	}
	return out.Projects, nil
}

func (c *Client) CreateProject(ctx context.Context, token, name, description string) (host.Project, error) {
	body, _ := json.Marshal(map[string]string{
		"name":        name,
		"description": description,
	})
	var p host.Project
	if err := c.do(ctx, http.MethodPost, "/v1/projects", token, body, &p); err != nil {
		return host.Project{}, err
	}
	return p, nil
}

func (c *Client) GetProject(ctx context.Context, token, idOrSlug string) (host.Project, error) {
	path := "/v1/projects/" + url.PathEscape(idOrSlug)
	var p host.Project
	if err := c.do(ctx, http.MethodGet, path, token, nil, &p); err != nil {
		return host.Project{}, err
	}
	return p, nil
}

func (c *Client) do(ctx context.Context, method, path, token string, body []byte, dest any) error {
	if c.Base == "" {
		return fmt.Errorf("host base URL required")
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, bytesReader(body))
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	if res.StatusCode == http.StatusUnauthorized {
		return host.ErrUnauthorized
	}
	if res.StatusCode == http.StatusNotFound {
		return host.ErrNotFound
	}
	if res.StatusCode == http.StatusConflict {
		return host.ErrAlreadyExists
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		msg := strings.TrimSpace(string(data))
		if msg == "" {
			msg = res.Status
		}
		return fmt.Errorf("host %s %s: %s", method, path, msg)
	}
	if dest == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, dest); err != nil {
		return fmt.Errorf("decode host response: %w", err)
	}
	return nil
}

func bytesReader(b []byte) io.Reader {
	if b == nil {
		return nil
	}
	return bytes.NewReader(b)
}
