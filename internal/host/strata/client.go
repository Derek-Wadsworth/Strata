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

// Client talks to a Strata host at Base (e.g. http://127.0.0.1:7420).
type Client struct {
	Base string
	HTTP *http.Client
	kind host.ProviderKind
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

// Register creates an account on the host and returns a session token.
func (c *Client) Register(ctx context.Context, username, password, displayName string) (string, host.User, error) {
	if displayName == "" {
		displayName = username
	}
	body, _ := json.Marshal(map[string]string{
		"username":    username,
		"password":    password,
		"displayName": displayName,
	})
	var resp struct {
		Token string    `json:"token"`
		User  host.User `json:"user"`
	}
	if err := c.do(ctx, http.MethodPost, "/v1/auth/register", "", body, &resp); err != nil {
		return "", host.User{}, err
	}
	if resp.Token == "" {
		return "", host.User{}, fmt.Errorf("host register: empty token")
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
	var p host.Project
	if err := c.do(ctx, http.MethodGet, projectPath(idOrSlug), token, nil, &p); err != nil {
		return host.Project{}, err
	}
	return p, nil
}

func (c *Client) AddMember(ctx context.Context, token, project, username string) error {
	body, _ := json.Marshal(map[string]string{"username": username})
	return c.do(ctx, http.MethodPost, projectPath(project)+"/members", token, body, nil)
}

func (c *Client) ListMergeRequests(ctx context.Context, token, project string) ([]host.MergeRequest, error) {
	var out struct {
		MergeRequests []host.MergeRequest `json:"mergeRequests"`
	}
	if err := c.do(ctx, http.MethodGet, projectPath(project)+"/mrs", token, nil, &out); err != nil {
		return nil, err
	}
	if out.MergeRequests == nil {
		return []host.MergeRequest{}, nil
	}
	return out.MergeRequests, nil
}

func (c *Client) CreateMergeRequest(ctx context.Context, token, project string, in host.MRInput) (host.MergeRequest, error) {
	body, _ := json.Marshal(map[string]string{
		"source":      in.Source,
		"target":      in.Target,
		"title":       in.Title,
		"description": in.Description,
	})
	var mr host.MergeRequest
	if err := c.do(ctx, http.MethodPost, projectPath(project)+"/mrs", token, body, &mr); err != nil {
		return host.MergeRequest{}, err
	}
	return mr, nil
}

func (c *Client) GetMergeRequest(ctx context.Context, token, project string, number int) (host.MergeRequest, error) {
	var mr host.MergeRequest
	if err := c.do(ctx, http.MethodGet, mrPath(project, number), token, nil, &mr); err != nil {
		return host.MergeRequest{}, err
	}
	return mr, nil
}

func (c *Client) MergeRequestDiff(ctx context.Context, token, project string, number int) (string, error) {
	var raw []byte
	if err := c.do(ctx, http.MethodGet, mrPath(project, number)+"/diff", token, nil, &raw); err != nil {
		return "", err
	}
	return string(raw), nil
}

func (c *Client) MergeMergeRequest(ctx context.Context, token, project string, number int, opts host.MergeOptions) (host.MergeRequest, error) {
	body, _ := json.Marshal(map[string]bool{"squash": opts.Squash})
	var mr host.MergeRequest
	if err := c.do(ctx, http.MethodPost, mrPath(project, number)+"/merge", token, body, &mr); err != nil {
		return host.MergeRequest{}, err
	}
	return mr, nil
}

func (c *Client) MergeRequestConflicts(ctx context.Context, token, project string, number int) (host.ConflictReport, error) {
	var rep host.ConflictReport
	if err := c.do(ctx, http.MethodGet, mrPath(project, number)+"/conflicts", token, nil, &rep); err != nil {
		return host.ConflictReport{}, err
	}
	if rep.Files == nil {
		rep.Files = []host.ConflictFile{}
	}
	return rep, nil
}

func (c *Client) ResolveMergeRequest(ctx context.Context, token, project string, number int, in host.ResolveInput) (host.MergeRequest, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return host.MergeRequest{}, err
	}
	var mr host.MergeRequest
	if err := c.do(ctx, http.MethodPost, mrPath(project, number)+"/resolve", token, body, &mr); err != nil {
		return host.MergeRequest{}, err
	}
	return mr, nil
}

func (c *Client) ListWorkflowRuns(ctx context.Context, token, project, commitSHA string) ([]host.WorkflowRun, error) {
	path := projectPath(project) + "/runs"
	if commitSHA != "" {
		path += "?commit=" + url.QueryEscape(commitSHA)
	}
	var out struct {
		Runs []host.WorkflowRun `json:"runs"`
	}
	if err := c.do(ctx, http.MethodGet, path, token, nil, &out); err != nil {
		return nil, err
	}
	if out.Runs == nil {
		return []host.WorkflowRun{}, nil
	}
	return out.Runs, nil
}

func (c *Client) GetWorkflowRun(ctx context.Context, token, project string, id int64) (host.WorkflowRun, error) {
	var run host.WorkflowRun
	if err := c.do(ctx, http.MethodGet, runPath(project, id), token, nil, &run); err != nil {
		return host.WorkflowRun{}, err
	}
	return run, nil
}

func (c *Client) WorkflowRunLog(ctx context.Context, token, project string, id int64) (string, error) {
	var raw []byte
	if err := c.do(ctx, http.MethodGet, runPath(project, id)+"/log", token, nil, &raw); err != nil {
		return "", err
	}
	return string(raw), nil
}

func (c *Client) RerunWorkflow(ctx context.Context, token, project string, id int64) (host.WorkflowRun, error) {
	var run host.WorkflowRun
	if err := c.do(ctx, http.MethodPost, runPath(project, id)+"/rerun", token, []byte("{}"), &run); err != nil {
		return host.WorkflowRun{}, err
	}
	return run, nil
}

func runPath(project string, id int64) string {
	return fmt.Sprintf("%s/runs/%d", projectPath(project), id)
}

func (c *Client) ListActivity(ctx context.Context, token, project string, limit int) ([]host.ActivityEvent, error) {
	path := "/v1/activity"
	if project != "" {
		path = projectPath(project) + "/activity"
	}
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", fmt.Sprintf("%d", limit))
	}
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out struct {
		Events []host.ActivityEvent `json:"events"`
	}
	if err := c.do(ctx, http.MethodGet, path, token, nil, &out); err != nil {
		return nil, err
	}
	if out.Events == nil {
		return []host.ActivityEvent{}, nil
	}
	return out.Events, nil
}

func (c *Client) ListMRComments(ctx context.Context, token, project string, number int) ([]host.MRComment, error) {
	var out struct {
		Comments []host.MRComment `json:"comments"`
	}
	if err := c.do(ctx, http.MethodGet, mrPath(project, number)+"/comments", token, nil, &out); err != nil {
		return nil, err
	}
	if out.Comments == nil {
		return []host.MRComment{}, nil
	}
	return out.Comments, nil
}

func (c *Client) AddMRComment(ctx context.Context, token, project string, number int, clientID, body string) (host.MRComment, error) {
	payload, _ := json.Marshal(map[string]string{
		"clientId": clientID,
		"body":     body,
	})
	var cm host.MRComment
	if err := c.do(ctx, http.MethodPost, mrPath(project, number)+"/comments", token, payload, &cm); err != nil {
		return host.MRComment{}, err
	}
	return cm, nil
}

func projectPath(idOrSlug string) string {
	return "/v1/projects/" + url.PathEscape(idOrSlug)
}

func mrPath(project string, number int) string {
	return fmt.Sprintf("%s/mrs/%d", projectPath(project), number)
}

// do performs a request. dest may be nil, a pointer to a JSON-decodable value,
// or *[]byte to receive the raw body (used for diffs).
func (c *Client) do(ctx context.Context, method, path, token string, body []byte, dest any) error {
	if c.Base == "" {
		return fmt.Errorf("host base URL required")
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, reader)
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
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return statusError(res.StatusCode, method, path, data)
	}
	switch d := dest.(type) {
	case nil:
		return nil
	case *[]byte:
		*d = data
		return nil
	default:
		if len(data) == 0 {
			return nil
		}
		if err := json.Unmarshal(data, dest); err != nil {
			return fmt.Errorf("decode host response: %w", err)
		}
		return nil
	}
}

// statusError maps HTTP failures onto host sentinel errors.
func statusError(status int, method, path string, data []byte) error {
	var apiErr struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	_ = json.Unmarshal(data, &apiErr)
	switch status {
	case http.StatusUnauthorized:
		return host.ErrUnauthorized
	case http.StatusForbidden:
		return host.ErrForbidden
	case http.StatusNotFound:
		return host.ErrNotFound
	case http.StatusConflict:
		switch apiErr.Code {
		case "merge_conflict":
			return host.ErrMergeConflict
		case "mr_closed":
			return host.ErrMRClosed
		case "stale_conflicts":
			return host.ErrConflictStale
		case "checks_failed":
			return host.ErrChecksFailed
		case "not_conflicted":
			return fmt.Errorf("this merge request has no conflicts to resolve")
		}
		return host.ErrAlreadyExists
	}
	msg := apiErr.Error
	if msg == "" {
		msg = strings.TrimSpace(string(data))
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	return fmt.Errorf("host %s %s: %s", method, path, msg)
}
