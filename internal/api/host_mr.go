package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/db"
	"github.com/Derek-Wadsworth/Strata/internal/gitsync"
	"github.com/Derek-Wadsworth/Strata/internal/host"
)

// HostMRList is a merge request list. Cached is true when the host was
// unreachable and the last known list was shown instead.
type HostMRList struct {
	Items  []host.MergeRequest `json:"items"`
	Cached bool                `json:"cached"`
}

// HostCommentResult reports whether a comment was posted or queued offline.
type HostCommentResult struct {
	Queued  bool           `json:"queued"`
	Comment host.MRComment `json:"comment"`
}

// mrCommentPayload is the outbox record for an offline comment.
type mrCommentPayload struct {
	Project  string `json:"project"`
	Number   int    `json:"number"`
	ClientID string `json:"clientId"`
	Body     string `json:"body"`
}

func mrCacheKey(project string) string { return "mrs:" + project }

// HostAddMember adds a user to a project. Only the owner may do this.
func (c *Client) HostAddMember(ctx context.Context, project, username string) error {
	p, token, err := c.account.Provider()
	if err != nil {
		return err
	}
	return p.AddMember(ctx, token, project, strings.TrimSpace(username))
}

// HostListMRs lists merge requests, falling back to the offline cache.
func (c *Client) HostListMRs(ctx context.Context, project string) (HostMRList, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return HostMRList{}, err
	}
	items, err := p.ListMergeRequests(ctx, token, project)
	if err != nil {
		if gitsync.IsConnectivityError(err) {
			if cached, ok := c.cachedMRs(project); ok {
				return HostMRList{Items: cached, Cached: true}, nil
			}
		}
		return HostMRList{}, err
	}
	if b, err := json.Marshal(items); err == nil {
		_ = c.database.PutRemoteCache(mrCacheKey(project), string(b), time.Now())
	}
	return HostMRList{Items: items}, nil
}

func (c *Client) cachedMRs(project string) ([]host.MergeRequest, bool) {
	entry, ok, err := c.database.GetRemoteCache(mrCacheKey(project))
	if err != nil || !ok {
		return nil, false
	}
	var items []host.MergeRequest
	if err := json.Unmarshal([]byte(entry.Body), &items); err != nil {
		return nil, false
	}
	return items, true
}

// HostCreateMR opens a merge request from source into target.
func (c *Client) HostCreateMR(ctx context.Context, project string, in host.MRInput) (host.MergeRequest, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return host.MergeRequest{}, err
	}
	return p.CreateMergeRequest(ctx, token, project, in)
}

// HostGetMR returns one merge request.
func (c *Client) HostGetMR(ctx context.Context, project string, number int) (host.MergeRequest, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return host.MergeRequest{}, err
	}
	return p.GetMergeRequest(ctx, token, project, number)
}

// HostMRDiff returns the unified diff a merge request introduces.
func (c *Client) HostMRDiff(ctx context.Context, project string, number int) (string, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return "", err
	}
	return p.MergeRequestDiff(ctx, token, project, number)
}

// HostMergeMR merges a merge request. Pass squash true for a single-parent squash commit.
// Returns host.ErrMergeConflict when the branches conflict.
func (c *Client) HostMergeMR(ctx context.Context, project string, number int, squash bool) (host.MergeRequest, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return host.MergeRequest{}, err
	}
	return p.MergeMergeRequest(ctx, token, project, number, host.MergeOptions{Squash: squash})
}

// HostMRConflicts lists the conflicts blocking a merge request.
func (c *Client) HostMRConflicts(ctx context.Context, project string, number int) (host.ConflictReport, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return host.ConflictReport{}, err
	}
	return p.MergeRequestConflicts(ctx, token, project, number)
}

// HostResolveMR sends conflict resolutions. The input carries the branch heads
// from the report; host.ErrConflictStale means they moved and the conflicts must be reloaded.
func (c *Client) HostResolveMR(ctx context.Context, project string, number int, in host.ResolveInput) (host.MergeRequest, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return host.MergeRequest{}, err
	}
	return p.ResolveMergeRequest(ctx, token, project, number, in)
}

// HostListActivity returns recent activity. project may be empty for all member projects.
func (c *Client) HostListActivity(ctx context.Context, project string, limit int) ([]host.ActivityEvent, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return nil, err
	}
	return p.ListActivity(ctx, token, project, limit)
}

// HostListRuns lists workflow runs for a project. commitSHA may be empty.
func (c *Client) HostListRuns(ctx context.Context, project, commitSHA string) ([]host.WorkflowRun, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return nil, err
	}
	return p.ListWorkflowRuns(ctx, token, project, commitSHA)
}

// HostGetRun returns one workflow run.
func (c *Client) HostGetRun(ctx context.Context, project string, id int64) (host.WorkflowRun, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return host.WorkflowRun{}, err
	}
	return p.GetWorkflowRun(ctx, token, project, id)
}

// HostRunLog returns the plain-text log for a workflow run.
func (c *Client) HostRunLog(ctx context.Context, project string, id int64) (string, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return "", err
	}
	return p.WorkflowRunLog(ctx, token, project, id)
}

// HostRerun queues a new run with the same workflow, event, and commit.
func (c *Client) HostRerun(ctx context.Context, project string, id int64) (host.WorkflowRun, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return host.WorkflowRun{}, err
	}
	return p.RerunWorkflow(ctx, token, project, id)
}

// HostListMRComments returns comments on a merge request.
func (c *Client) HostListMRComments(ctx context.Context, project string, number int) ([]host.MRComment, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return nil, err
	}
	return p.ListMRComments(ctx, token, project, number)
}

// HostAddMRComment posts a comment. When the host is unreachable the comment is
// queued in the outbox and sent later with the same client ID, so retries never duplicate it.
func (c *Client) HostAddMRComment(ctx context.Context, project string, number int, body string) (HostCommentResult, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return HostCommentResult{}, fmt.Errorf("comment is empty")
	}
	clientID, err := newClientID()
	if err != nil {
		return HostCommentResult{}, err
	}
	p, token, err := c.account.Provider()
	if err != nil {
		return HostCommentResult{}, err
	}
	cm, err := p.AddMRComment(ctx, token, project, number, clientID, body)
	if err != nil {
		if !gitsync.IsConnectivityError(err) {
			return HostCommentResult{}, err
		}
		payload, _ := json.Marshal(mrCommentPayload{
			Project: project, Number: number, ClientID: clientID, Body: body,
		})
		if _, qerr := c.database.EnqueueOutbox(db.OutboxHostMRComment, string(payload), time.Now()); qerr != nil {
			return HostCommentResult{}, qerr
		}
		return HostCommentResult{Queued: true}, nil
	}
	return HostCommentResult{Comment: cm}, nil
}

// replayHostMRComment sends one queued comment. Safe to run more than once.
func (c *Client) replayHostMRComment(payload string) error {
	var pl mrCommentPayload
	if err := json.Unmarshal([]byte(payload), &pl); err != nil {
		return err
	}
	p, token, err := c.account.Provider()
	if err != nil {
		return err
	}
	_, err = p.AddMRComment(context.Background(), token, pl.Project, pl.Number, pl.ClientID, pl.Body)
	if errors.Is(err, host.ErrNotFound) {
		// The merge request or project is gone; drop the comment instead of retrying forever.
		return nil
	}
	return err
}

func newClientID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
