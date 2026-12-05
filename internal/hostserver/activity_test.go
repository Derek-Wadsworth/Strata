package hostserver

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/host"
)

func TestActivityFeed(t *testing.T) {
	base := startHost(t)
	ada := register(t, base, "ada")
	bob := register(t, base, "bob")
	proj := createProject(t, base, ada, "Feed App")
	slug := "feed-app"

	ws := newWorkspace(t, proj.CloneURL)
	mainSHA := commitBranch(t, ws, "main", "", "hello\n")
	featureSHA := commitBranch(t, ws, "feature", mainSHA, "hello\nworld\n")

	// Push activity from the post-receive spool.
	deadline := time.Now().Add(10 * time.Second)
	var sawPush bool
	for time.Now().Before(deadline) {
		code, body := doJSON(t, http.MethodGet, base+"/v1/projects/"+slug+"/activity", ada, "")
		if code != http.StatusOK {
			t.Fatalf("activity: %d %s", code, body)
		}
		var out struct {
			Events []host.ActivityEvent `json:"events"`
		}
		_ = json.Unmarshal(body, &out)
		for _, e := range out.Events {
			if e.Kind == host.ActivityPush && strings.Contains(e.Summary, "feature") {
				sawPush = true
				break
			}
		}
		if sawPush {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !sawPush {
		t.Fatal("expected push activity for feature")
	}

	if code, _ := doJSON(t, http.MethodPost, base+"/v1/projects/"+slug+"/members", ada,
		`{"username":"bob"}`); code != http.StatusOK {
		t.Fatal("add bob")
	}

	code, body := doJSON(t, http.MethodPost, base+"/v1/projects/"+slug+"/mrs", ada,
		`{"source":"feature","target":"main","title":"Add world"}`)
	if code != http.StatusCreated {
		t.Fatalf("create MR: %d %s", code, body)
	}

	code, body = doJSON(t, http.MethodPost, base+"/v1/projects/"+slug+"/mrs/1/comments", bob,
		`{"clientId":"a1","body":"nice"}`)
	if code != http.StatusCreated {
		t.Fatalf("comment: %d %s", code, body)
	}
	// Idempotent retry must not duplicate the activity row.
	_, _ = doJSON(t, http.MethodPost, base+"/v1/projects/"+slug+"/mrs/1/comments", bob,
		`{"clientId":"a1","body":"nice"}`)

	code, body = doJSON(t, http.MethodPost, base+"/v1/projects/"+slug+"/mrs/1/merge", ada, `{}`)
	if code != http.StatusOK {
		t.Fatalf("merge: %d %s", code, body)
	}

	code, body = doJSON(t, http.MethodGet, base+"/v1/activity", bob, "")
	if code != http.StatusOK {
		t.Fatalf("global feed: %d %s", code, body)
	}
	var feed struct {
		Events []host.ActivityEvent `json:"events"`
	}
	_ = json.Unmarshal(body, &feed)
	kinds := map[string]int{}
	for _, e := range feed.Events {
		if e.Project != slug {
			t.Fatalf("leaked other project: %+v", e)
		}
		kinds[e.Kind]++
	}
	for _, want := range []string{host.ActivityMROpened, host.ActivityMRCommented, host.ActivityMRMerged} {
		if kinds[want] < 1 {
			t.Fatalf("missing %s in %#v (feature=%s)", want, kinds, featureSHA)
		}
	}
	if kinds[host.ActivityMRCommented] != 1 {
		t.Fatalf("comment activity duplicated: %d", kinds[host.ActivityMRCommented])
	}

	// Non-member sees nothing for this project.
	carol := register(t, base, "carol")
	code, body = doJSON(t, http.MethodGet, base+"/v1/projects/"+slug+"/activity", carol, "")
	if code != http.StatusNotFound {
		t.Fatalf("carol activity: %d %s", code, body)
	}
}
