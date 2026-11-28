package docextract

import (
	"strings"
	"unicode/utf8"
)

func extractMarkdown(data []byte) (Result, error) {
	if !utf8.Valid(data) {
		return Result{}, errInvalidUTF8
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return Result{Text: text, Format: FormatMarkdown}, nil
}
