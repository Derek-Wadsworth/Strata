package filetype

import (
	"bytes"
	"io"
	"net/http"
	"path/filepath"
	"strings"
)

// Generic is the fallback for unknown / binary types: metadata only, no line diff.
type Generic struct{}

func (Generic) Name() string { return "generic" }

func (Generic) Match(path string, header []byte) bool {
	return true
}

func (Generic) Diff(path string, a, b io.Reader) (Result, error) {
	oldData, err := readAll(a)
	if err != nil {
		return Result{}, err
	}
	newData, err := readAll(b)
	if err != nil {
		return Result{}, err
	}
	format := detectFormat(path, oldData)
	if format == "application/octet-stream" && len(newData) > 0 {
		format = detectFormat(path, newData)
	}
	return Result{
		Kind:    KindGeneric,
		Plugin:  "generic",
		Format:  format,
		SizeA:   int64(len(oldData)),
		SizeB:   int64(len(newData)),
		Changed: !bytes.Equal(oldData, newData),
	}, nil
}

func (Generic) Preview(path string, r io.Reader) (Preview, error) {
	data, err := readAll(r)
	if err != nil {
		return Preview{}, err
	}
	return Preview{
		Kind:   KindGeneric,
		Plugin: "generic",
		Format: detectFormat(path, data),
		Size:   int64(len(data)),
	}, nil
}

func detectFormat(path string, data []byte) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".pdf":
		return "application/pdf"
	case ".zip":
		return "application/zip"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".mp4":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	}
	if len(data) == 0 {
		return "application/octet-stream"
	}
	return http.DetectContentType(data)
}
