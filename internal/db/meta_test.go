package db

import (
	"path/filepath"
	"testing"
	"time"
)

func TestMigrationAddsSnapshotMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "strata.db")
	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()

	id, err := d.UpsertActiveFile(`/tmp/meta.txt`, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	hash := "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899"
	if _, err := d.InsertVersion(id, hash, 4, time.Now(), nil, nil, VersionMeta{
		Branch:     "feature/x",
		BaseCommit: "abc123def456",
		Cause:      CauseGitPull,
	}); err != nil {
		t.Fatal(err)
	}

	versions, err := d.ListVersions(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 1 {
		t.Fatalf("len=%d", len(versions))
	}
	v := versions[0]
	if v.Branch != "feature/x" || v.BaseCommit != "abc123def456" || v.Cause != CauseGitPull {
		t.Fatalf("version = %+v", v)
	}

	// Re-open: migration is idempotent and history survives.
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer d2.Close()
	versions, err = d2.ListVersions(id)
	if err != nil {
		t.Fatal(err)
	}
	if versions[0].BaseCommit != "abc123def456" || versions[0].Cause != CauseGitPull {
		t.Fatalf("after reopen: %+v", versions[0])
	}
}

func TestGitSnapshotsExcludedFromStatsEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "strata.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	id, err := d.UpsertActiveFile(`/tmp/work.txt`, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	h1 := "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899"
	h2 := "bbccddeeff00112233445566778899aabbccddeeff00112233445566778899aa"
	if _, err := d.InsertVersion(id, h1, 1, time.Now(), nil, nil, VersionMeta{Cause: CauseSave}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.InsertVersion(id, h2, 2, time.Now().Add(time.Minute), nil, nil, VersionMeta{
		Cause:      CauseGitCheckout,
		Branch:     "main",
		BaseCommit: "deadbeef",
	}); err != nil {
		t.Fatal(err)
	}

	events, err := d.ListActiveVersionEvents()
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1 (git excluded)", len(events))
	}
	if events[0].Cause != CauseSave {
		t.Fatalf("cause = %s", events[0].Cause)
	}
}

func TestIsGitCause(t *testing.T) {
	if !IsGitCause(CauseGitMerge) || IsGitCause(CauseSave) || IsGitCause(CauseRestore) {
		t.Fatal("IsGitCause mismatch")
	}
}
