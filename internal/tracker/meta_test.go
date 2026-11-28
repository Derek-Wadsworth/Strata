package tracker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Derek-Wadsworth/Strata/internal/db"
)

func TestUserSaveHasLinearMeta(t *testing.T) {
	tr := newTestTracker(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Add(path); err != nil {
		t.Fatal(err)
	}
	hist, err := tr.History(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(hist) != 1 {
		t.Fatalf("hist=%d", len(hist))
	}
	if hist[0].Branch != "" {
		t.Fatalf("want empty branch outside git, got %q", hist[0].Branch)
	}
	if hist[0].BaseCommit != "" || hist[0].Cause != db.CauseSave {
		t.Fatalf("meta = %+v", hist[0])
	}
}

func TestRecordGitSnapshotExcludedFromDashboard(t *testing.T) {
	tr := newTestTracker(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Add(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := tr.RecordGitSnapshot(path, db.CauseGitPull, "main", "abcdef1234567890")
	if err != nil {
		t.Fatal(err)
	}
	if res.Skipped || res.VersionNum != 2 {
		t.Fatalf("res=%+v", res)
	}
	hist, err := tr.History(path)
	if err != nil {
		t.Fatal(err)
	}
	if hist[1].Cause != db.CauseGitPull || hist[1].BaseCommit != "abcdef1234567890" {
		t.Fatalf("v2 = %+v", hist[1])
	}
	dash, err := tr.Dashboard()
	if err != nil {
		t.Fatal(err)
	}
	if dash.TotalVersions != 1 {
		t.Fatalf("dashboard counted git snapshot: totalVersions=%d", dash.TotalVersions)
	}
}
