package filetype

import (
	"testing"
)

func TestDefaultPicksText(t *testing.T) {
	d := Default().For("notes.txt", []byte("hello\n"))
	if d.Name() != "text" {
		t.Fatalf("plugin = %s, want text", d.Name())
	}
	res, err := Default().Diff("notes.txt", []byte("a\n"), []byte("a\nb\n"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != KindText || res.Plugin != "text" || res.LinesAdded != 1 || res.LinesRemoved != 0 {
		t.Fatalf("result = %+v", res)
	}
	if len(res.Hunks) == 0 {
		t.Fatal("expected text hunks")
	}
}

func TestDefaultPicksImage(t *testing.T) {
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 1, 2}
	d := Default().For("lake.png", png)
	if d.Name() != "image" {
		t.Fatalf("plugin = %s, want image", d.Name())
	}
	res, err := Default().Diff("lake.png", png, append(append([]byte{}, png...), 9))
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != KindImage || !res.Changed {
		t.Fatalf("result = %+v", res)
	}
}

func TestDefaultFallsBackToGeneric(t *testing.T) {
	bin := []byte{0x00, 0x01, 0x02, 0xff}
	d := Default().For("blob.dat", bin)
	if d.Name() != "generic" {
		t.Fatalf("plugin = %s, want generic", d.Name())
	}
	res, err := Default().Diff("blob.dat", bin, append(bin, 0x03))
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != KindGeneric {
		t.Fatalf("kind = %s", res.Kind)
	}
	if res.SizeA != 4 || res.SizeB != 5 || !res.Changed {
		t.Fatalf("result = %+v", res)
	}
	prev, err := Default().Preview("blob.dat", bin)
	if err != nil {
		t.Fatal(err)
	}
	if prev.Kind != KindGeneric || prev.Size != 4 || prev.Format == "" {
		t.Fatalf("preview = %+v", prev)
	}
}

func TestTextDiffStillWorksThroughPlugin(t *testing.T) {
	res, err := Text{}.Diff("a.txt", bytesReader([]byte("hello\n")), bytesReader([]byte("world\n")))
	if err != nil {
		t.Fatal(err)
	}
	td := res.TextDiff()
	if td.Binary || td.LinesAdded != 1 || td.LinesRemoved != 1 {
		t.Fatalf("text diff = %+v", td)
	}
}

func TestUnknownTypePreviewAndRestoreShape(t *testing.T) {
	// Preview must expose format/size so UI can show metadata; restore stays in tracker.
	data := []byte{0xde, 0xad, 0x00, 0xbe, 0xef}
	prev, err := Default().Preview(`C:\tmp\mystery.bin`, data)
	if err != nil {
		t.Fatal(err)
	}
	if prev.Kind != KindGeneric {
		t.Fatalf("kind = %s", prev.Kind)
	}
	if prev.Size != int64(len(data)) {
		t.Fatalf("size = %d", prev.Size)
	}
	if prev.Format == "" {
		t.Fatal("expected format")
	}
	if prev.TextSample != "" {
		t.Fatalf("generic should not expose text sample: %q", prev.TextSample)
	}
}
