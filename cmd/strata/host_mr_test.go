package main

import (
	"testing"

	"github.com/Derek-Wadsworth/Strata/internal/host"
)

func TestTakeSideCoversEveryHunkAndWholeFile(t *testing.T) {
	rep := host.ConflictReport{
		Source: "s", Target: "t",
		Files: []host.ConflictFile{
			{Path: "a.txt", Kind: host.ConflictText, Hunks: []host.ConflictHunk{{Index: 0}, {Index: 1}}},
			{Path: "bin.dat", Kind: host.ConflictWhole, Reason: "binary"},
		},
	}
	in := takeSide(rep, "source")
	if in.Source != "s" || in.Target != "t" || len(in.Files) != 2 {
		t.Fatalf("input = %+v", in)
	}
	text, whole := in.Files[0], in.Files[1]
	if len(text.Hunks) != 2 || text.Hunks[0].Choice != "source" || text.Hunks[1].Choice != "source" || text.Side != "" {
		t.Fatalf("text file = %+v", text)
	}
	if whole.Side != "source" || len(whole.Hunks) != 0 {
		t.Fatalf("whole file = %+v", whole)
	}
}

func TestParseHostMergeArgs(t *testing.T) {
	slug, n, squash, err := parseHostMergeArgs([]string{"merge", "demo", "3"})
	if err != nil || slug != "demo" || n != 3 || squash {
		t.Fatalf("plain merge: %s %d %v %v", slug, n, squash, err)
	}
	slug, n, squash, err = parseHostMergeArgs([]string{"merge", "demo", "!4", "--squash"})
	if err != nil || slug != "demo" || n != 4 || !squash {
		t.Fatalf("squash merge: %s %d %v %v", slug, n, squash, err)
	}
	if _, _, _, err := parseHostMergeArgs([]string{"merge", "demo", "1", "--nope"}); err == nil {
		t.Fatal("expected error for bad flag")
	}
}

func TestParseMRNumber(t *testing.T) {
	for in, want := range map[string]int{"3": 3, "!12": 12, " 7 ": 7} {
		got, err := parseMRNumber(in)
		if err != nil || got != want {
			t.Fatalf("parseMRNumber(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "0", "-1", "abc", "!"} {
		if _, err := parseMRNumber(bad); err == nil {
			t.Fatalf("parseMRNumber(%q) should fail", bad)
		}
	}
}
