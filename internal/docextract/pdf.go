package docextract

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// extractPDF pulls readable Latin strings from uncompressed PDF content streams.
// Encrypted or heavily compressed PDFs fall through to the generic viewer.
func extractPDF(data []byte) (Result, error) {
	if len(data) < 5 || !bytes.HasPrefix(data, []byte("%PDF")) {
		return Result{}, fmt.Errorf("not a PDF")
	}
	var parts []string
	// Scan for (...) string literals and BT...ET text blocks' parentheses.
	i := 0
	for i < len(data) {
		if data[i] == '(' {
			s, next, ok := readPDFString(data, i)
			if ok && looksLikeText(s) {
				parts = append(parts, s)
			}
			i = next
			continue
		}
		i++
	}
	text := strings.Join(parts, " ")
	text = collapseSpaces(text)
	if len(strings.TrimSpace(text)) < 8 {
		return Result{}, fmt.Errorf("could not extract enough text from PDF")
	}
	return Result{Text: text, Format: FormatPDF}, nil
}

func readPDFString(data []byte, start int) (string, int, bool) {
	if start >= len(data) || data[start] != '(' {
		return "", start + 1, false
	}
	var b strings.Builder
	depth := 0
	i := start
	for i < len(data) {
		c := data[i]
		if c == '\\' && i+1 < len(data) {
			i++
			esc := data[i]
			switch esc {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'b', 'f':
				// ignore
			case '(', ')', '\\':
				b.WriteByte(esc)
			default:
				b.WriteByte(esc)
			}
			i++
			continue
		}
		if c == '(' {
			depth++
			if depth > 1 {
				b.WriteByte(c)
			}
			i++
			continue
		}
		if c == ')' {
			depth--
			if depth == 0 {
				return b.String(), i + 1, true
			}
			b.WriteByte(c)
			i++
			continue
		}
		b.WriteByte(c)
		i++
	}
	return "", len(data), false
}

func looksLikeText(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return false
	}
	if !utf8.ValidString(s) {
		return false
	}
	letters := 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsSpace(r) || unicode.IsPunct(r) {
			letters++
		}
	}
	return letters*2 >= len([]rune(s))
}

func collapseSpaces(s string) string {
	var b strings.Builder
	prevSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}
