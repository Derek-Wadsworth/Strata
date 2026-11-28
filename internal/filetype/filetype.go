// Package filetype provides a plug-in registry for per-type diff and preview.
package filetype

import (
	"io"
	"sync"

	"github.com/Derek-Wadsworth/Strata/internal/diff"
)

// Kind classifies how a file should be shown and compared.
type Kind string

const (
	KindText    Kind = "text"
	KindImage   Kind = "image"
	KindGeneric Kind = "generic"
)

// Differ is implemented by each file-type plug-in.
type Differ interface {
	Name() string
	Match(path string, header []byte) bool
	Diff(path string, a, b io.Reader) (Result, error)
	Preview(path string, r io.Reader) (Preview, error)
}

// Result is a structured comparison from a plug-in.
type Result struct {
	Kind         Kind
	Plugin       string
	Format       string
	SizeA        int64
	SizeB        int64
	Changed      bool
	LinesAdded   int
	LinesRemoved int
	Hunks        []diff.Hunk
}

// Preview is metadata (and optional text sample) for a single version.
type Preview struct {
	Kind       Kind
	Plugin     string
	Format     string
	Size       int64
	TextSample string // truncated; empty when not text
}

// TextDiff converts a filetype Result into the legacy diff.Result shape.
func (r Result) TextDiff() diff.Result {
	if r.Kind != KindText {
		return diff.Result{Binary: true}
	}
	return diff.Result{
		LinesAdded:   r.LinesAdded,
		LinesRemoved: r.LinesRemoved,
		Hunks:        r.Hunks,
	}
}

// Registry picks the first matching Differ for a path and header.
type Registry struct {
	mu      sync.RWMutex
	plugins []Differ
}

// New returns an empty registry.
func New() *Registry {
	return &Registry{}
}

// Register appends a plug-in. Order matters: first Match wins.
func (r *Registry) Register(d Differ) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plugins = append(r.plugins, d)
}

// For returns the first plug-in that matches path and header.
// If none match, it returns the Generic plug-in.
func (r *Registry) For(path string, header []byte) Differ {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, d := range r.plugins {
		if d.Match(path, header) {
			return d
		}
	}
	return Generic{}
}

// Diff selects a plug-in using path and the first side's header, then diffs.
func (r *Registry) Diff(path string, a, b []byte) (Result, error) {
	header := a
	if len(header) == 0 {
		header = b
	}
	d := r.For(path, header)
	return d.Diff(path, bytesReader(a), bytesReader(b))
}

// Preview selects a plug-in and returns a single-version preview.
func (r *Registry) Preview(path string, data []byte) (Preview, error) {
	d := r.For(path, data)
	return d.Preview(path, bytesReader(data))
}

var (
	defaultOnce sync.Once
	defaultReg  *Registry
)

// Default returns the shared registry with image, document, text, and generic plug-ins.
func Default() *Registry {
	defaultOnce.Do(func() {
		defaultReg = New()
		defaultReg.Register(Image{})
		defaultReg.Register(Document{})
		defaultReg.Register(Text{})
		defaultReg.Register(Generic{})
	})
	return defaultReg
}
