package host_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/credstore"
	"github.com/Derek-Wadsworth/Strata/internal/gitx"
	"github.com/Derek-Wadsworth/Strata/internal/host"
	"github.com/Derek-Wadsworth/Strata/internal/host/strata"
	"github.com/Derek-Wadsworth/Strata/internal/hostserver"
)

func TestAccountSignInRoundTrip(t *testing.T) {
	if err := gitx.Available(); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	srv, err := hostserver.New(hostserver.Options{Addr: "127.0.0.1:0", DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.ListenAndServe() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})
	select {
	case <-srv.Ready():
	case <-time.After(3 * time.Second):
		t.Fatal("host server not ready")
	}
	base := srv.BaseURL()
	res, err := http.Post(base+"/v1/auth/register", "application/json",
		strings.NewReader(`{"username":"bev","password":"pw"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		t.Fatalf("register %d", res.StatusCode)
	}

	factory := func(kind host.ProviderKind, baseURL string) (host.Provider, error) {
		return strata.New(baseURL), nil
	}
	acct := host.NewAccount(credstore.NewMemory(), factory)
	ctx := context.Background()
	sess, err := acct.SignIn(ctx, host.KindStrata, base, host.Credentials{Username: "bev", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if sess.User.Username != "bev" {
		t.Fatalf("%+v", sess)
	}
	cur, err := acct.Current(ctx)
	if err != nil || cur.User.Username != "bev" {
		t.Fatalf("current=%+v err=%v", cur, err)
	}
	p, tok, err := acct.Provider()
	if err != nil || tok == "" {
		t.Fatal(err)
	}
	proj, err := p.CreateProject(ctx, tok, "Notes", "")
	if err != nil {
		t.Fatal(err)
	}
	list, err := p.ListProjects(ctx, tok)
	if err != nil || len(list) != 1 || list[0].ID != proj.ID {
		t.Fatalf("%v", list)
	}
	if err := acct.SignOut(); err != nil {
		t.Fatal(err)
	}
	if _, err := acct.Current(ctx); err != host.ErrNotSignedIn {
		t.Fatalf("want not signed in, got %v", err)
	}
}
