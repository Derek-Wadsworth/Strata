package conflict

import (
	"errors"
	"testing"
)

const twoHunks = "top\n" +
	"<<<<<<< main\n" +
	"MAIN one\n" +
	"MAIN two\n" +
	"=======\n" +
	"FEAT one\n" +
	">>>>>>> feature\n" +
	"middle\n" +
	"<<<<<<< main\n" +
	"MAIN last\n" +
	"=======\n" +
	">>>>>>> feature\n" +
	"bottom\n"

func TestParseSplitsTextAndHunks(t *testing.T) {
	doc, err := Parse([]byte(twoHunks))
	if err != nil {
		t.Fatal(err)
	}
	if doc.HunkCount() != 2 {
		t.Fatalf("hunks = %d, want 2", doc.HunkCount())
	}
	hunks := doc.Hunks()
	if hunks[0].Target != "MAIN one\nMAIN two\n" || hunks[0].Source != "FEAT one\n" {
		t.Fatalf("hunk 0 = %q / %q", hunks[0].Target, hunks[0].Source)
	}
	// An empty source side is valid (the source deleted those lines).
	if hunks[1].Target != "MAIN last\n" || hunks[1].Source != "" {
		t.Fatalf("hunk 1 = %q / %q", hunks[1].Target, hunks[1].Source)
	}
}

func TestParseDiff3DropsBaseSection(t *testing.T) {
	data := "<<<<<<< main\nours\n||||||| base\noriginal\n=======\ntheirs\n>>>>>>> feature\n"
	doc, err := Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	h := doc.Hunks()
	if len(h) != 1 || h[0].Target != "ours\n" || h[0].Source != "theirs\n" {
		t.Fatalf("diff3 hunk = %+v", h)
	}
}

func TestParseNoMarkersIsPlainText(t *testing.T) {
	doc, err := Parse([]byte("just\ntext\n"))
	if err != nil {
		t.Fatal(err)
	}
	if doc.HunkCount() != 0 {
		t.Fatalf("hunks = %d, want 0", doc.HunkCount())
	}
	out, err := Render(doc, nil)
	if err != nil || string(out) != "just\ntext\n" {
		t.Fatalf("render = %q, %v", out, err)
	}
}

func TestParseUnterminated(t *testing.T) {
	_, err := Parse([]byte("<<<<<<< main\nours\n=======\ntheirs\n"))
	if !errors.Is(err, ErrUnterminated) {
		t.Fatalf("err = %v, want ErrUnterminated", err)
	}
}

func TestRenderEachChoice(t *testing.T) {
	doc, err := Parse([]byte(twoHunks))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Render(doc, []Choice{
		{Side: SideTarget},
		{Side: SideSource},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Hunk 2's source side is empty, so choosing source drops those lines.
	want := "top\nMAIN one\nMAIN two\nmiddle\nbottom\n"
	if string(out) != want {
		t.Fatalf("target/source render:\n%q\nwant\n%q", out, want)
	}

	out, err = Render(doc, []Choice{
		{Side: SideBoth},
		{Side: SideCustom, Text: "merged last"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want = "top\nMAIN one\nMAIN two\nFEAT one\nmiddle\nmerged last\nbottom\n"
	if string(out) != want {
		t.Fatalf("both/custom render:\n%q\nwant\n%q", out, want)
	}

	// A custom empty text deletes the hunk.
	out, err = Render(doc, []Choice{{Side: SideCustom}, {Side: SideCustom}})
	if err != nil || string(out) != "top\nmiddle\nbottom\n" {
		t.Fatalf("delete render = %q, %v", out, err)
	}
}

func TestRenderRejectsWrongCountAndUnknownChoice(t *testing.T) {
	doc, err := Parse([]byte(twoHunks))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Render(doc, []Choice{{Side: SideTarget}}); err == nil {
		t.Fatal("expected count error")
	}
	if _, err := Render(doc, []Choice{{Side: "yours"}, {Side: SideSource}}); err == nil {
		t.Fatal("expected unknown choice error")
	}
}

func TestIsBinary(t *testing.T) {
	if !IsBinary([]byte{0x89, 'P', 0, 1}) {
		t.Fatal("NUL byte should be binary")
	}
	if IsBinary([]byte("plain text\n")) {
		t.Fatal("plain text should not be binary")
	}
}
