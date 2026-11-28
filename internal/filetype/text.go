package filetype

import (
	"bytes"
	"io"

	"github.com/Derek-Wadsworth/Strata/internal/diff"
	"github.com/Derek-Wadsworth/Strata/internal/docextract"
	"github.com/Derek-Wadsworth/Strata/internal/media"
)

const textSampleLimit = 4 * 1024

// Text diffs UTF-8 / plain text files via the shared diff package.
type Text struct{}

func (Text) Name() string { return "text" }

func (Text) Match(path string, header []byte) bool {
	if media.IsImagePath(path) || media.IsImageData(header) {
		return false
	}
	if docextract.Supported(path) {
		return false
	}
	return !diff.IsBinary(header)
}

func (Text) Diff(path string, a, b io.Reader) (Result, error) {
	oldData, err := readAll(a)
	if err != nil {
		return Result{}, err
	}
	newData, err := readAll(b)
	if err != nil {
		return Result{}, err
	}
	// Full-content binary check (header-only Match can miss late NULs).
	if diff.IsBinary(oldData) || diff.IsBinary(newData) {
		return Generic{}.Diff(path, bytesReader(oldData), bytesReader(newData))
	}
	cmp := diff.Compare(oldData, newData)
	return Result{
		Kind:         KindText,
		Plugin:       "text",
		Format:       "text/plain",
		SizeA:        int64(len(oldData)),
		SizeB:        int64(len(newData)),
		Changed:      !bytes.Equal(oldData, newData),
		LinesAdded:   cmp.LinesAdded,
		LinesRemoved: cmp.LinesRemoved,
		Hunks:        cmp.Hunks,
	}, nil
}

func (Text) Preview(path string, r io.Reader) (Preview, error) {
	data, err := readAll(r)
	if err != nil {
		return Preview{}, err
	}
	if diff.IsBinary(data) {
		return Generic{}.Preview(path, bytesReader(data))
	}
	sample := string(data)
	if len(data) > textSampleLimit {
		sample = string(data[:textSampleLimit]) + "\n…"
	}
	return Preview{
		Kind:       KindText,
		Plugin:     "text",
		Format:     "text/plain",
		Size:       int64(len(data)),
		TextSample: sample,
	}, nil
}
