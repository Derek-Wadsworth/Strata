// Package docextract pulls plain text out of common document formats
// so the filetype registry can reuse the line diff.
package docextract

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Format names returned alongside extracted text.
const (
	FormatMarkdown = "text/markdown"
	FormatDOCX     = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	FormatXLSX     = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	FormatPDF      = "application/pdf"
)

// Result is extracted plain text plus a format label.
type Result struct {
	Text   string
	Format string
}

// Supported reports whether path looks like a document we try to extract.
func Supported(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".docx", ".xlsx", ".pdf":
		return true
	default:
		return false
	}
}

// Extract returns plain text for path's format.
// On failure the error should cause callers to fall back to the generic view.
func Extract(path string, data []byte) (Result, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".md", ".markdown":
		return extractMarkdown(data)
	case ".docx":
		return extractDOCX(data)
	case ".xlsx":
		return extractXLSX(data)
	case ".pdf":
		return extractPDF(data)
	default:
		return Result{}, fmt.Errorf("unsupported document type: %s", ext)
	}
}
