package gitsync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/db"
	"github.com/Derek-Wadsworth/Strata/internal/gitx"
)

func requireGit(t *testing.T) {
	t.Helper()
	if err := gitx.Available(); err != nil {
		t.Skip("git not available:", err)
	}
}

func openDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "strata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func initRepo(t *testing.T) (string, *gitx.Runner) {
	t.Helper()
	requireGit(t)
	dir := t.TempDir()
	r := &gitx.Runner{Timeout: 60 * time.Second}
	if err := r.Init(dir); err != nil {
		t.Fatal(err)
	}
	_, _ = r.Run(dir, "config", "user.email", "strata@test.local")
	_, _ = r.Run(dir, "config", "user.name", "Strata Test")
	return dir, r
}

func TestIsConnectivityError(t *testing.T) {
	if !IsConnectivityError(errors.New("fatal: unable to access 'https://example.com/x.git/': Could not resolve host")) {
		t.Fatal("expected connectivity")
	}
	if IsConnectivityError(errors.New("rejected: non-fast-forward")) {
		t.Fatal("merge rejection is not connectivity")
	}
}

func TestOutboxEnqueueAndReplayPush(t *testing.T) {
	requireGit(t)
	database := openDB(t)

	bare := filepath.Join(t.TempDir(), "remote.git")
	r := &gitx.Runner{Timeout: 60 * time.Second}
	if _, err := r.Run("", "init", "--bare", bare); err != nil {
		t.Fatal(err)
	}

	local, lr := initRepo(t)
	path := filepath.Join(local, "a.txt")
	if err := os.WriteFile(path, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := lr.Add(local, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := lr.Commit(local, "initial"); err != nil {
		t.Fatal(err)
	}
	if _, err := lr.Run(local, "remote", "add", "origin", bare); err != nil {
		t.Fatal(err)
	}
	if _, err := lr.Run(local, "push", "-u", "origin", "HEAD"); err != nil {
		t.Fatal(err)
	}

	// Second commit, queue push via outbox, then replay.
	if err := os.WriteFile(path, []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := lr.Add(local, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := lr.Commit(local, "second"); err != nil {
		t.Fatal(err)
	}

	svc := New(database, Options{Interval: time.Hour})
	id, err := svc.EnqueuePush(local)
	if err != nil || id == 0 {
		t.Fatalf("enqueue: id=%d err=%v", id, err)
	}
	n, _ := database.CountOutbox()
	if n != 1 {
		t.Fatalf("outbox count=%d", n)
	}
	if err := svc.ReplayOutbox(context.Background()); err != nil {
		t.Fatal(err)
	}
	n, _ = database.CountOutbox()
	if n != 0 {
		t.Fatalf("outbox after replay=%d", n)
	}
	// Bare should have the second commit.
	out, err := r.Run(bare, "log", "--oneline", "-1")
	if err != nil {
		t.Fatal(err)
	}
	if out == "" {
		t.Fatal("expected remote log")
	}
}

func TestFetchAndAheadBehind(t *testing.T) {
	requireGit(t)
	database := openDB(t)

	bare := filepath.Join(t.TempDir(), "remote.git")
	r := &gitx.Runner{Timeout: 60 * time.Second}
	if _, err := r.Run("", "init", "--bare", bare); err != nil {
		t.Fatal(err)
	}

	a, ar := initRepo(t)
	path := filepath.Join(a, "a.txt")
	_ = os.WriteFile(path, []byte("one\n"), 0o644)
	_ = ar.Add(a, "a.txt")
	_, _ = ar.Commit(a, "initial")
	_, _ = ar.Run(a, "remote", "add", "origin", bare)
	_, _ = ar.Run(a, "push", "-u", "origin", "HEAD")

	b := filepath.Join(t.TempDir(), "clone")
	if err := r.Clone(bare, b); err != nil {
		t.Fatal(err)
	}
	_, _ = r.Run(b, "config", "user.email", "strata@test.local")
	_, _ = r.Run(b, "config", "user.name", "Strata Test")

	// Advance remote via a.
	_ = os.WriteFile(path, []byte("two\n"), 0o644)
	_ = ar.Add(a, "a.txt")
	_, _ = ar.Commit(a, "second")
	_, _ = ar.Run(a, "push", "origin", "HEAD")

	if _, err := database.UpsertGitRepo(b, time.Now()); err != nil {
		t.Fatal(err)
	}
	svc := New(database, Options{Interval: time.Hour})
	if err := svc.FetchNow(context.Background(), b); err != nil {
		t.Fatal(err)
	}
	ahead, behind, err := gitx.AheadBehind(b)
	if err != nil {
		t.Fatal(err)
	}
	if ahead != 0 || behind < 1 {
		t.Fatalf("ahead=%d behind=%d", ahead, behind)
	}
	st, err := svc.Status()
	if err != nil || !st.Online {
		t.Fatalf("status=%+v err=%v", st, err)
	}
}

func TestFormatStatus(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	msg := formatStatus(Status{Online: false, OutboxCount: 2}, now)
	if msg != "Offline · 2 changes waiting to send" {
		t.Fatalf("%q", msg)
	}
	msg = formatStatus(Status{Online: true, LastSyncedAt: now.Add(-3 * time.Hour)}, now)
	if msg != "Last synced 3 hours ago" {
		t.Fatalf("%q", msg)
	}
}

func TestIsConnectivityErrorWindowsMessages(t *testing.T) {
	for _, msg := range []string{
		"dial tcp 127.0.0.1:7420: connectivity: No connection could be made because the target machine actively refused it.",
		"dial tcp: lookup strata.example: no such host",
		"wsarecv: An existing connection was forcibly closed by the remote host.",
	} {
		if !IsConnectivityError(errors.New(msg)) {
			t.Fatalf("expected connectivity error for %q", msg)
		}
	}
	if IsConnectivityError(errors.New("merge conflict: resolve it in your branch")) {
		t.Fatal("merge conflict is not connectivity")
	}
}

func TestRegisterHandlerReplaysCustomKind(t *testing.T) {
	database := openDB(t)
	svc := New(database, Options{Interval: time.Hour})

	var got []string
	svc.RegisterHandler("test-kind", func(payload string) error {
		got = append(got, payload)
		return nil
	})
	if _, err := database.EnqueueOutbox("test-kind", `{"n":1}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReplayOutbox(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != `{"n":1}` {
		t.Fatalf("handler got %v", got)
	}
	if n, _ := database.CountOutbox(); n != 0 {
		t.Fatalf("outbox after replay=%d", n)
	}
}
