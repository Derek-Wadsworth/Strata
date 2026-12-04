// Package conflict parses text merge conflicts written by git (the default
// "merge" style, or "diff3" with a base section) and renders a resolved file
// from one choice per conflict hunk. It has no git dependency.
package conflict

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
)

// Choice names for resolving one hunk.
const (
	SideTarget = "target" // keep the target branch's lines
	SideSource = "source" // keep the source branch's lines
	SideBoth   = "both"   // target lines, then source lines
	SideCustom = "custom" // replace the hunk with Choice.Text
)

// ErrUnterminated means the file has a conflict start marker without a matching end marker.
var ErrUnterminated = errors.New("conflict markers are unbalanced")

const (
	startMarker = "<<<<<<<"
	baseMarker  = "|||||||"
	midMarker   = "======="
	endMarker   = ">>>>>>>"
)

// Segment is either literal text shared by both sides, or one conflict hunk.
type Segment struct {
	Conflict bool
	Text     string // literal text when Conflict is false
	Target   string // target branch lines (trailing newline kept) when Conflict is true
	Source   string // source branch lines when Conflict is true
}

// Document is a file split into literal text and conflict hunks, in file order.
type Document struct {
	Segments []Segment
}

// HunkCount is the number of conflict hunks in the document.
func (d Document) HunkCount() int {
	n := 0
	for _, s := range d.Segments {
		if s.Conflict {
			n++
		}
	}
	return n
}

// Hunks returns the conflict hunks in file order.
func (d Document) Hunks() []Segment {
	var out []Segment
	for _, s := range d.Segments {
		if s.Conflict {
			out = append(out, s)
		}
	}
	return out
}

// Choice resolves one hunk. Text is used only when Side is SideCustom.
type Choice struct {
	Side string
	Text string
}

// IsBinary reports whether data looks like a binary file (contains a NUL byte).
// Git's own check looks at the first 8000 bytes; the whole buffer is used here.
func IsBinary(data []byte) bool {
	return bytes.IndexByte(data, 0) >= 0
}

// Parse splits data into text and conflict hunks. A file with no conflict
// markers parses to a single text segment (HunkCount is 0).
func Parse(data []byte) (Document, error) {
	const (
		stateText = iota
		stateTarget
		stateBase
		stateSource
	)
	var (
		doc    Document
		text   strings.Builder
		target strings.Builder
		source strings.Builder
		state  = stateText
	)
	flushText := func() {
		if text.Len() > 0 {
			doc.Segments = append(doc.Segments, Segment{Text: text.String()})
			text.Reset()
		}
	}
	for _, line := range splitLines(string(data)) {
		bare := strings.TrimRight(line, "\r\n")
		switch state {
		case stateText:
			if strings.HasPrefix(bare, startMarker) {
				flushText()
				target.Reset()
				source.Reset()
				state = stateTarget
			} else {
				text.WriteString(line)
			}
		case stateTarget:
			switch {
			case strings.HasPrefix(bare, baseMarker):
				state = stateBase
			case bare == midMarker:
				state = stateSource
			default:
				target.WriteString(line)
			}
		case stateBase:
			if bare == midMarker {
				state = stateSource
			}
		case stateSource:
			if strings.HasPrefix(bare, endMarker) {
				doc.Segments = append(doc.Segments, Segment{
					Conflict: true,
					Target:   target.String(),
					Source:   source.String(),
				})
				state = stateText
			} else {
				source.WriteString(line)
			}
		}
	}
	if state != stateText {
		return Document{}, ErrUnterminated
	}
	flushText()
	return doc, nil
}

// Render returns the resolved file. choices has one entry per conflict hunk,
// in file order. Literal text passes through unchanged.
func Render(doc Document, choices []Choice) ([]byte, error) {
	if want := doc.HunkCount(); len(choices) != want {
		return nil, fmt.Errorf("expected %d hunk choice(s), got %d", want, len(choices))
	}
	var out strings.Builder
	hunk := 0
	for _, seg := range doc.Segments {
		if !seg.Conflict {
			out.WriteString(seg.Text)
			continue
		}
		text, err := hunkText(seg, choices[hunk])
		if err != nil {
			return nil, fmt.Errorf("hunk %d: %w", hunk+1, err)
		}
		out.WriteString(text)
		hunk++
	}
	return []byte(out.String()), nil
}

func hunkText(seg Segment, c Choice) (string, error) {
	switch c.Side {
	case SideTarget:
		return seg.Target, nil
	case SideSource:
		return seg.Source, nil
	case SideBoth:
		return withNewline(seg.Target) + withNewline(seg.Source), nil
	case SideCustom:
		return withNewline(c.Text), nil
	default:
		return "", fmt.Errorf("unknown choice %q (want target, source, both, or custom)", c.Side)
	}
}

// withNewline ends a non-empty block with a newline so the next line starts cleanly.
func withNewline(s string) string {
	if s == "" || strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

// splitLines splits s into lines, keeping each line's terminator.
func splitLines(s string) []string {
	lines := strings.SplitAfter(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
