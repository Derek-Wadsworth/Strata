package docextract

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestExtractMarkdown(t *testing.T) {
	res, err := Extract("notes.md", []byte("# Hello\n\nworld\n"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Format != FormatMarkdown || !strings.Contains(res.Text, "Hello") {
		t.Fatalf("%+v", res)
	}
}

func TestExtractDOCXParagraphChange(t *testing.T) {
	oldDoc := minimalDOCX(t, "Alpha paragraph", "Unchanged line")
	newDoc := minimalDOCX(t, "Beta paragraph", "Unchanged line")

	oldRes, err := Extract("spec.docx", oldDoc)
	if err != nil {
		t.Fatal(err)
	}
	newRes, err := Extract("spec.docx", newDoc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(oldRes.Text, "Alpha paragraph") {
		t.Fatalf("old text = %q", oldRes.Text)
	}
	if !strings.Contains(newRes.Text, "Beta paragraph") {
		t.Fatalf("new text = %q", newRes.Text)
	}
	if strings.Contains(newRes.Text, "Alpha paragraph") {
		t.Fatal("new text still has old paragraph")
	}
}

func TestExtractXLSXCells(t *testing.T) {
	data := minimalXLSX(t, "Hello", "World")
	res, err := Extract("sheet.xlsx", data)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text, "Hello") || !strings.Contains(res.Text, "World") {
		t.Fatalf("xlsx text = %q", res.Text)
	}
	if !strings.Contains(res.Text, "sheet1!A1") {
		t.Fatalf("missing cell ref: %q", res.Text)
	}
}

func TestExtractPDFHeuristic(t *testing.T) {
	// Minimal-ish PDF with a literal string.
	pdf := []byte("%PDF-1.4\n1 0 obj<<>>endobj\nBT (Hello PDF World) Tj ET\n%%EOF\n")
	res, err := Extract("a.pdf", pdf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text, "Hello PDF World") {
		t.Fatalf("pdf text = %q", res.Text)
	}
}

func TestSupported(t *testing.T) {
	if !Supported(`C:\tmp\a.docx`) || !Supported("x.md") || Supported("a.txt") {
		t.Fatal("Supported mismatch")
	}
}

func minimalDOCX(t *testing.T, paragraphs ...string) []byte {
	t.Helper()
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	body.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for _, p := range paragraphs {
		body.WriteString(`<w:p><w:r><w:t>`)
		body.WriteString(p)
		body.WriteString(`</w:t></w:r></w:p>`)
	}
	body.WriteString(`</w:body></w:document>`)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(body.String())); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func minimalXLSX(t *testing.T, a1, b1 string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	ss := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="2" uniqueCount="2">` +
		`<si><t>` + a1 + `</t></si><si><t>` + b1 + `</t></si></sst>`
	w, err := zw.Create("xl/sharedStrings.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(ss)); err != nil {
		t.Fatal(err)
	}

	sheet := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` +
		`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>` +
		`</sheetData></worksheet>`
	w, err = zw.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(sheet)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
