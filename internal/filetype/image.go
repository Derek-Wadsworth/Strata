package filetype

import (
	"bytes"
	"fmt"
	"io"

	"github.com/Derek-Wadsworth/Strata/internal/imagediff"
	"github.com/Derek-Wadsworth/Strata/internal/media"
)

// Image recognizes common image formats and supplies decode metadata.
// Full pixel analysis lives in internal/imagediff (used by the tracker API).
type Image struct{}

func (Image) Name() string { return "image" }

func (Image) Match(path string, header []byte) bool {
	return media.IsImagePath(path) || media.IsImageData(header)
}

func (Image) Diff(path string, a, b io.Reader) (Result, error) {
	oldData, err := readAll(a)
	if err != nil {
		return Result{}, err
	}
	newData, err := readAll(b)
	if err != nil {
		return Result{}, err
	}
	format := media.MIME(path, oldData)
	if format == "application/octet-stream" {
		format = media.MIME(path, newData)
	}
	// Prefer decoded format when available.
	if da, err := imagediff.Decode(oldData); err == nil && da.Format != "" {
		format = da.Format
	}
	return Result{
		Kind:    KindImage,
		Plugin:  "image",
		Format:  format,
		SizeA:   int64(len(oldData)),
		SizeB:   int64(len(newData)),
		Changed: !bytes.Equal(oldData, newData),
	}, nil
}

func (Image) Preview(path string, r io.Reader) (Preview, error) {
	data, err := readAll(r)
	if err != nil {
		return Preview{}, err
	}
	format := media.MIME(path, data)
	sample := ""
	if d, err := imagediff.Decode(data); err == nil {
		if d.Format != "" {
			format = d.Format
		}
		sample = fmt.Sprintf("%dx%d", d.Width, d.Height)
	}
	return Preview{
		Kind:       KindImage,
		Plugin:     "image",
		Format:     format,
		Size:       int64(len(data)),
		TextSample: sample, // dimensions as "WxH" for Content metadata
	}, nil
}
