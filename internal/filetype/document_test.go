package filetype

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestDocumentDiffDOCXParagraph(t *testing.T) {
	oldDoc := makeDOCX(t, "Original sentence.")
	newDoc := makeDOCX(t, "Edited sentence.")
	res, err := Default().Diff("design.docx", oldDoc, newDoc)
	if err != nil {
		t.Fatal(err)
	}
	if res.Plugin != "document" || res.Kind != KindText {
		t.Fatalf("result = %+v", res)
	}
	if res.LinesAdded < 1 || res.LinesRemoved < 1 {
		t.Fatalf("expected paragraph change stats, got +%d -%d hunks=%v", res.LinesAdded, res.LinesRemoved, res.Hunks)
	}
	joined := ""
	for _, h := range res.Hunks {
		for _, line := range h.Lines {
			joined += line.Text + "\n"
		}
	}
	if !strings.Contains(joined, "Edited sentence.") || !strings.Contains(joined, "Original sentence.") {
		t.Fatalf("diff text missing paragraphs:\n%s", joined)
	}
}

func TestDocumentDiffMarkdown(t *testing.T) {
	res, err := Default().Diff("readme.md", []byte("one\n"), []byte("one\ntwo\n"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Plugin != "document" || res.LinesAdded != 1 {
		t.Fatalf("%+v", res)
	}
}

func TestDocumentFallsBackWhenCorrupt(t *testing.T) {
	res, err := Default().Diff("broken.docx", []byte("not-a-zip"), []byte("also-bad"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != KindGeneric || res.Plugin != "generic" {
		t.Fatalf("want generic fallback, got %+v", res)
	}
}

func TestDefaultPicksDocumentBeforeText(t *testing.T) {
	d := Default().For("notes.md", []byte("# hi\n"))
	if d.Name() != "document" {
		t.Fatalf("plugin = %s", d.Name())
	}
}

func makeDOCX(t *testing.T, paragraph string) []byte {
	t.Helper()
	xml := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
		`<w:body><w:p><w:r><w:t>` + paragraph + `</w:t></w:r></w:p></w:body></w:document>`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(xml)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
