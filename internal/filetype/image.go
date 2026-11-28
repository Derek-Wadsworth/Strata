package filetype

import (
	"bytes"
	"io"

	"github.com/Derek-Wadsworth/Strata/internal/media"
)

// Image recognizes common image formats. Pixel diffs are handled in the GUI (M15);
// this plug-in marks the kind and supplies preview metadata.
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
	return Preview{
		Kind:   KindImage,
		Plugin: "image",
		Format: media.MIME(path, data),
		Size:   int64(len(data)),
	}, nil
}
