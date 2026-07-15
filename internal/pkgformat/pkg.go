package pkgformat

import (
	"archive/zip"
	"bufio"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"wallpaperunpack/internal/texconv"
)

var magicPattern = regexp.MustCompile(`^PKGV[0-9]{4}$`)

type Entry struct {
	Name   string
	Offset int64
	Length int64
}

type Package struct {
	Magic     string
	Entries   []Entry
	TotalSize int64
}

type Limits struct {
	MaxEntries        int
	MaxExtractedBytes int64
}

type ConversionStats struct {
	Converted int
	Preserved int
	Warnings  []string
}

func Parse(file *os.File, limits Limits) (Package, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return Package{}, err
	}
	stat, err := file.Stat()
	if err != nil {
		return Package{}, err
	}
	reader := bufio.NewReader(file)
	magic, err := readString(reader, 32)
	if err != nil {
		return Package{}, fmt.Errorf("read package magic: %w", err)
	}
	if !magicPattern.MatchString(magic) {
		return Package{}, fmt.Errorf("unsupported package magic %q", magic)
	}

	entryCount, err := readInt32(reader)
	if err != nil {
		return Package{}, fmt.Errorf("read entry count: %w", err)
	}
	if entryCount < 0 || int64(entryCount) > int64(limits.MaxEntries) {
		return Package{}, fmt.Errorf("entry count %d exceeds limit", entryCount)
	}

	entries := make([]Entry, 0, entryCount)
	seen := make(map[string]struct{}, entryCount)
	var total int64
	for i := int32(0); i < entryCount; i++ {
		name, err := readString(reader, 255)
		if err != nil {
			return Package{}, fmt.Errorf("read entry %d name: %w", i, err)
		}
		name, err = safePath(name)
		if err != nil {
			return Package{}, fmt.Errorf("entry %d: %w", i, err)
		}
		key := strings.ToLower(name)
		if _, exists := seen[key]; exists {
			return Package{}, fmt.Errorf("duplicate entry path %q", name)
		}
		seen[key] = struct{}{}

		offset, err := readInt32(reader)
		if err != nil {
			return Package{}, fmt.Errorf("read entry %q offset: %w", name, err)
		}
		length, err := readInt32(reader)
		if err != nil {
			return Package{}, fmt.Errorf("read entry %q length: %w", name, err)
		}
		if offset < 0 || length < 0 {
			return Package{}, fmt.Errorf("entry %q has a negative offset or length", name)
		}
		if total > limits.MaxExtractedBytes-int64(length) {
			return Package{}, fmt.Errorf("extracted size exceeds limit")
		}
		total += int64(length)
		entries = append(entries, Entry{Name: name, Offset: int64(offset), Length: int64(length)})
	}

	dataStart, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return Package{}, err
	}
	// bufio may have read ahead, so derive the logical position from buffered bytes.
	dataStart -= int64(reader.Buffered())
	dataSize := stat.Size() - dataStart
	if dataSize < 0 {
		return Package{}, errors.New("package header exceeds file size")
	}
	for i := range entries {
		entry := &entries[i]
		if entry.Offset > dataSize || entry.Length > dataSize-entry.Offset {
			return Package{}, fmt.Errorf("entry %q points outside the package", entry.Name)
		}
		entry.Offset += dataStart
	}
	return Package{Magic: magic, Entries: entries, TotalSize: total}, nil
}

func WriteZIP(source *os.File, outputPath string, pkg Package, progress func(files int, bytes int64)) (ConversionStats, error) {
	var stats ConversionStats
	tempPath := outputPath + ".partial"
	output, err := os.OpenFile(tempPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return stats, err
	}
	keep := false
	defer func() {
		_ = output.Close()
		if !keep {
			_ = os.Remove(tempPath)
		}
	}()

	zw := zip.NewWriter(output)
	zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(w, flate.BestSpeed)
	})
	originalNames := make(map[string]struct{}, len(pkg.Entries))
	for _, entry := range pkg.Entries {
		originalNames[strings.ToLower(entry.Name)] = struct{}{}
	}
	var written int64
	for index, entry := range pkg.Entries {
		name := entry.Name
		var converted []byte
		if strings.EqualFold(path.Ext(entry.Name), ".tex") {
			result, conversionErr := texconv.Convert(io.NewSectionReader(source, entry.Offset, entry.Length), entry.Length)
			candidate := texconv.OutputName(entry.Name, result.Extension)
			_, collides := originalNames[strings.ToLower(candidate)]
			if conversionErr == nil && !collides {
				name = candidate
				converted = result.Data
				stats.Converted++
			} else {
				stats.Preserved++
				if collides && conversionErr == nil {
					conversionErr = fmt.Errorf("converted name %q collides with an existing entry", candidate)
				}
				stats.Warnings = append(stats.Warnings, fmt.Sprintf("%s: %v", entry.Name, conversionErr))
			}
		}
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetModTime(time.Unix(0, 0).UTC())
		writer, err := zw.CreateHeader(header)
		if err != nil {
			return stats, fmt.Errorf("create zip entry %q: %w", name, err)
		}
		if converted != nil {
			if _, err := writer.Write(converted); err != nil {
				return stats, fmt.Errorf("write converted texture %q: %w", name, err)
			}
		} else {
			copied, err := io.Copy(writer, io.NewSectionReader(source, entry.Offset, entry.Length))
			if err != nil {
				return stats, fmt.Errorf("write zip entry %q: %w", entry.Name, err)
			}
			if copied != entry.Length {
				return stats, fmt.Errorf("short read for entry %q", entry.Name)
			}
		}
		written += entry.Length
		progress(index+1, written)
	}
	if len(stats.Warnings) > 0 {
		warningName := "TEX_CONVERSION_WARNINGS.txt"
		if _, exists := originalNames[strings.ToLower(warningName)]; exists {
			warningName = "__TEX_CONVERSION_WARNINGS.txt"
		}
		warning, err := zw.Create(warningName)
		if err != nil {
			return stats, err
		}
		if _, err := io.WriteString(warning, "Some TEX files could not be converted and were preserved as-is:\n\n"+strings.Join(stats.Warnings, "\n")); err != nil {
			return stats, err
		}
	}
	if err := zw.Close(); err != nil {
		return stats, err
	}
	if err := output.Sync(); err != nil {
		return stats, err
	}
	if err := output.Close(); err != nil {
		return stats, err
	}
	if err := os.Rename(tempPath, outputPath); err != nil {
		return stats, err
	}
	keep = true
	return stats, nil
}

func readInt32(reader io.Reader) (int32, error) {
	var value int32
	err := binary.Read(reader, binary.LittleEndian, &value)
	return value, err
}

func readString(reader io.Reader, max int32) (string, error) {
	length, err := readInt32(reader)
	if err != nil {
		return "", err
	}
	if length < 1 || length > max {
		return "", fmt.Errorf("invalid string length %d", length)
	}
	data := make([]byte, length)
	if _, err := io.ReadFull(reader, data); err != nil {
		return "", err
	}
	if !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
		return "", errors.New("invalid UTF-8 string")
	}
	return string(data), nil
}

func safePath(value string) (string, error) {
	value = strings.ReplaceAll(value, `\`, "/")
	if value == "" || strings.HasPrefix(value, "/") || (len(value) >= 2 && value[1] == ':') {
		return "", fmt.Errorf("unsafe path %q", value)
	}
	cleaned := path.Clean(value)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("unsafe path %q", value)
	}
	return cleaned, nil
}
