package pkgformat

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fixtureEntry struct {
	name string
	data []byte
}

func TestParseAndWriteZIP(t *testing.T) {
	entries := []fixtureEntry{{"materials/wall.tex", rawTEXFixture()}, {"project.json", []byte(`{"title":"demo"}`)}}
	file := writeFixture(t, "PKGV0005", entries, nil)
	pkg, err := Parse(file, Limits{MaxEntries: 10, MaxExtractedBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Magic != "PKGV0005" || len(pkg.Entries) != 2 {
		t.Fatalf("unexpected package: %#v", pkg)
	}
	out := filepath.Join(t.TempDir(), "result.zip")
	stats, err := WriteZIP(file, out, pkg, func(int, int64) {})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Converted != 1 || stats.Preserved != 0 {
		t.Fatalf("unexpected conversion stats: %#v", stats)
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	if len(zr.File) != 2 || zr.File[0].Name != "materials/wall.png" || zr.File[1].Name != "project.json" {
		t.Fatalf("unexpected zip entries: %#v", zr.File)
	}
	for i, entry := range zr.File {
		r, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		_ = r.Close()
		if i == 0 {
			img, decodeErr := png.Decode(bytes.NewReader(data))
			if decodeErr != nil || img.Bounds().Dx() != 2 || img.Bounds().Dy() != 1 {
				t.Fatalf("invalid converted PNG: %v", decodeErr)
			}
			continue
		}
		if err != nil || entry.Name != entries[i].name || !bytes.Equal(data, entries[i].data) {
			t.Fatalf("zip entry mismatch: %s %q", entry.Name, data)
		}
	}
}

func rawTEXFixture() []byte {
	var output bytes.Buffer
	writeCString := func(value string) { output.WriteString(value); output.WriteByte(0) }
	writeCString("TEXV0005")
	writeCString("TEXI0001")
	for _, value := range []int32{0, 0, 2, 1, 2, 1, 0} {
		_ = binary.Write(&output, binary.LittleEndian, value)
	}
	writeCString("TEXB0001")
	for _, value := range []int32{1, 1, 2, 1, 8} {
		_ = binary.Write(&output, binary.LittleEndian, value)
	}
	output.Write([]byte{255, 0, 0, 255, 0, 255, 0, 255})
	return output.Bytes()
}

func TestParseRejectsUnsafeAndMalformedPackages(t *testing.T) {
	tests := []struct {
		name    string
		magic   string
		entries []fixtureEntry
		mutate  func([]byte)
		limit   Limits
		want    string
	}{
		{"bad magic", "BADV0005", []fixtureEntry{{"a", []byte("x")}}, nil, Limits{10, 100}, "magic"},
		{"traversal", "PKGV0005", []fixtureEntry{{"../secret", []byte("x")}}, nil, Limits{10, 100}, "unsafe path"},
		{"absolute", "PKGV0005", []fixtureEntry{{"C:/secret", []byte("x")}}, nil, Limits{10, 100}, "unsafe path"},
		{"duplicate", "PKGV0005", []fixtureEntry{{"A.txt", []byte("x")}, {"a.txt", []byte("y")}}, nil, Limits{10, 100}, "duplicate"},
		{"size limit", "PKGV0005", []fixtureEntry{{"a", []byte("large")}}, nil, Limits{10, 3}, "extracted size"},
		{"entry limit", "PKGV0005", []fixtureEntry{{"a", []byte("x")}}, nil, Limits{0, 100}, "entry count"},
		{"out of bounds", "PKGV0005", []fixtureEntry{{"a", []byte("x")}}, func(data []byte) { binary.LittleEndian.PutUint32(data[21:25], 9999) }, Limits{10, 100}, "outside"},
		{"truncated", "PKGV0005", []fixtureEntry{{"a", []byte("x")}}, func(data []byte) { data = data[:4] }, Limits{10, 100}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := fixtureBytes(tt.magic, tt.entries)
			if tt.name == "truncated" {
				data = data[:4]
			} else if tt.mutate != nil {
				tt.mutate(data)
			}
			path := filepath.Join(t.TempDir(), "input.pkg")
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			file, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			_, err = Parse(file, tt.limit)
			if err == nil || (tt.want != "" && !strings.Contains(err.Error(), tt.want)) {
				t.Fatalf("got %v, want error containing %q", err, tt.want)
			}
		})
	}
}

func TestWriteZIPPreservesInvalidTextureAndAddsWarning(t *testing.T) {
	file := writeFixture(t, "PKGV0005", []fixtureEntry{{"bad.tex", []byte("not-a-texture")}}, nil)
	pkg, err := Parse(file, Limits{MaxEntries: 10, MaxExtractedBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "result.zip")
	stats, err := WriteZIP(file, out, pkg, func(int, int64) {})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Converted != 0 || stats.Preserved != 1 || len(stats.Warnings) != 1 {
		t.Fatalf("unexpected conversion stats: %#v", stats)
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	if len(zr.File) != 2 || zr.File[0].Name != "bad.tex" || zr.File[1].Name != "TEX_CONVERSION_WARNINGS.txt" {
		t.Fatalf("unexpected zip entries: %#v", zr.File)
	}
}

func writeFixture(t *testing.T, magic string, entries []fixtureEntry, mutate func([]byte)) *os.File {
	t.Helper()
	data := fixtureBytes(magic, entries)
	if mutate != nil {
		mutate(data)
	}
	name := filepath.Join(t.TempDir(), "input.pkg")
	if err := os.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return file
}

func fixtureBytes(magic string, entries []fixtureEntry) []byte {
	var header bytes.Buffer
	writeString(&header, magic)
	_ = binary.Write(&header, binary.LittleEndian, int32(len(entries)))
	var offset int32
	for _, entry := range entries {
		writeString(&header, entry.name)
		_ = binary.Write(&header, binary.LittleEndian, offset)
		_ = binary.Write(&header, binary.LittleEndian, int32(len(entry.data)))
		offset += int32(len(entry.data))
	}
	for _, entry := range entries {
		header.Write(entry.data)
	}
	return header.Bytes()
}

func writeString(buffer *bytes.Buffer, value string) {
	_ = binary.Write(buffer, binary.LittleEndian, int32(len(value)))
	buffer.WriteString(value)
}
