package filetype

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"

	"github.com/Derek-Wadsworth/Strata/internal/diff"
	"github.com/Derek-Wadsworth/Strata/internal/docextract"
)

// Document extracts text from Markdown / Office / PDF files and reuses the line diff.
// Extraction failures fall back to the generic metadata view.
type Document struct{}

func (Document) Name() string { return "document" }

func (Document) Match(path string, header []byte) bool {
	return docextract.Supported(path)
}

func (Document) Diff(path string, a, b io.Reader) (Result, error) {
	oldData, err := readAll(a)
	if err != nil {
		return Result{}, err
	}
	newData, err := readAll(b)
	if err != nil {
		return Result{}, err
	}
	oldExt, errOld := docextract.Extract(path, oldData)
	newExt, errNew := docextract.Extract(path, newData)
	if errOld != nil || errNew != nil {
		return Generic{}.Diff(path, bytesReader(oldData), bytesReader(newData))
	}
	format := oldExt.Format
	if format == "" {
		format = newExt.Format
	}
	cmp := diff.Compare([]byte(oldExt.Text), []byte(newExt.Text))
	return Result{
		Kind:         KindText,
		Plugin:       "document",
		Format:       format,
		SizeA:        int64(len(oldData)),
		SizeB:        int64(len(newData)),
		Changed:      !bytes.Equal(oldData, newData) || oldExt.Text != newExt.Text,
		LinesAdded:   cmp.LinesAdded,
		LinesRemoved: cmp.LinesRemoved,
		Hunks:        cmp.Hunks,
	}, nil
}

func (Document) Preview(path string, r io.Reader) (Preview, error) {
	data, err := readAll(r)
	if err != nil {
		return Preview{}, err
	}
	ext, err := docextract.Extract(path, data)
	if err != nil {
		return Generic{}.Preview(path, bytesReader(data))
	}
	sample := ext.Text
	if len(sample) > textSampleLimit {
		sample = sample[:textSampleLimit] + "\n…"
	}
	format := ext.Format
	if format == "" {
		format = strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	}
	return Preview{
		Kind:       KindText,
		Plugin:     "document",
		Format:     format,
		Size:       int64(len(data)),
		TextSample: sample,
	}, nil
}
