package hostserver

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/gitx"
	"github.com/Derek-Wadsworth/Strata/internal/host"
	"github.com/Derek-Wadsworth/Strata/internal/host/strata"
)

func TestHostRegisterLoginProjects(t *testing.T) {
	if err := gitx.Available(); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	srv, err := New(Options{Addr: "127.0.0.1:0", DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv.opts.Addr = ln.Addr().String()
	srv.http.Addr = srv.opts.Addr
	go func() { _ = srv.http.Serve(ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})

	base := "http://" + srv.Addr()
	client := strata.New(base)

	ctx := context.Background()
	res, err := http.Post(base+"/v1/auth/register", "application/json",
		strings.NewReader(`{"username":"ada","password":"secret","displayName":"Ada"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		t.Fatalf("register status %d", res.StatusCode)
	}

	token, user, err := client.SignIn(ctx, host.Credentials{Username: "ada", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if user.Username != "ada" || token == "" {
		t.Fatalf("user=%+v token=%q", user, token)
	}
	me, err := client.WhoAmI(ctx, token)
	if err != nil || me.Username != "ada" {
		t.Fatalf("me=%+v err=%v", me, err)
	}
	p, err := client.CreateProject(ctx, token, "Demo App", "first project")
	if err != nil {
		t.Fatal(err)
	}
	if p.Slug != "demo-app" || p.CloneURL == "" {
		t.Fatalf("%+v", p)
	}
	list, err := client.ListProjects(ctx, token)
	if err != nil || len(list) != 1 {
		t.Fatalf("list=%v err=%v", list, err)
	}
	got, err := client.GetProject(ctx, token, p.Slug)
	if err != nil || got.ID != p.ID {
		t.Fatalf("get=%+v err=%v", got, err)
	}
}
