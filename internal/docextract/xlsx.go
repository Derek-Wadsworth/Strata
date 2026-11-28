package docextract

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

func extractXLSX(data []byte) (Result, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Result{}, fmt.Errorf("open xlsx: %w", err)
	}
	shared, err := loadSharedStrings(zr)
	if err != nil {
		return Result{}, err
	}
	var lines []string
	for _, f := range zr.File {
		name := f.Name
		if !strings.HasPrefix(name, "xl/worksheets/sheet") || !strings.HasSuffix(name, ".xml") {
			continue
		}
		sheetName := strings.TrimSuffix(strings.TrimPrefix(name, "xl/worksheets/"), ".xml")
		rc, err := f.Open()
		if err != nil {
			return Result{}, err
		}
		sheetLines, err := extractSheetCells(rc, sheetName, shared)
		rc.Close()
		if err != nil {
			return Result{}, err
		}
		lines = append(lines, sheetLines...)
	}
	if len(lines) == 0 {
		return Result{}, fmt.Errorf("xlsx has no worksheet cells")
	}
	return Result{Text: strings.Join(lines, "\n"), Format: FormatXLSX}, nil
}

func loadSharedStrings(zr *zip.Reader) ([]string, error) {
	var ssFile *zip.File
	for _, f := range zr.File {
		if f.Name == "xl/sharedStrings.xml" || f.Name == "xl/SharedStrings.xml" {
			ssFile = f
			break
		}
	}
	if ssFile == nil {
		return nil, nil
	}
	rc, err := ssFile.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	var (
		out     []string
		cur     strings.Builder
		inSI    bool
		inT     bool
	)
	dec := xml.NewDecoder(rc)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("sharedStrings: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch local(t.Name) {
			case "si":
				inSI = true
				cur.Reset()
			case "t":
				inT = true
			}
		case xml.EndElement:
			switch local(t.Name) {
			case "t":
				inT = false
			case "si":
				if inSI {
					out = append(out, cur.String())
				}
				inSI = false
			}
		case xml.CharData:
			if inSI && inT {
				cur.Write(t)
			}
		}
	}
	return out, nil
}

func extractSheetCells(r io.Reader, sheet string, shared []string) ([]string, error) {
	dec := xml.NewDecoder(r)
	var (
		lines   []string
		ref     string
		cellType string
		inV     bool
		value   strings.Builder
	)
	flush := func() {
		if ref == "" {
			return
		}
		v := value.String()
		if cellType == "s" {
			idx, err := strconv.Atoi(strings.TrimSpace(v))
			if err == nil && idx >= 0 && idx < len(shared) {
				v = shared[idx]
			}
		}
		lines = append(lines, fmt.Sprintf("%s!%s\t%s", sheet, ref, v))
		ref = ""
		cellType = ""
		value.Reset()
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("sheet %s: %w", sheet, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch local(t.Name) {
			case "c":
				ref = attr(t, "r")
				cellType = attr(t, "t")
				value.Reset()
			case "v", "t":
				inV = true
			}
		case xml.EndElement:
			switch local(t.Name) {
			case "v", "t":
				inV = false
			case "c":
				flush()
			}
		case xml.CharData:
			if inV {
				value.Write(t)
			}
		}
	}
	return lines, nil
}

func attr(se xml.StartElement, name string) string {
	for _, a := range se.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
