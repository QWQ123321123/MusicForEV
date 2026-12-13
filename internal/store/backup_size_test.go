package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"testing"
)

func TestBackupSizeLimitBothDirections(t *testing.T) {
	doc := backupDocument{SchemaVersion: 1, Tracks: []backupTrack{{Title: "雨夜\n\"Live\" & Stars"}}}
	var expected bytes.Buffer
	enc := json.NewEncoder(&expected)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		t.Fatal(err)
	}
	limit := expected.Len()
	var buf bytes.Buffer
	if err := writeBackupJSON(&buf, &doc, limit); err != nil || !bytes.Equal(buf.Bytes(), expected.Bytes()) {
		t.Fatalf("export at limit: %d bytes, want %d, err = %v", buf.Len(), limit, err)
	}
	got, err := readBackupJSON(bytes.NewReader(buf.Bytes()), limit)
	if err != nil || !bytes.Equal(got, expected.Bytes()) {
		t.Fatalf("import at limit: %d bytes, err = %v", len(got), err)
	}
	if _, err := readBackupJSON(&buf, limit-1); !errors.Is(err, errBackupTooLarge) {
		t.Fatalf("oversize import: %v", err)
	}
	buf.Reset()
	if err := writeBackupJSON(&buf, &doc, limit-1); !errors.Is(err, errBackupTooLarge) || buf.Len() != 0 {
		t.Fatalf("oversize export: wrote %d bytes, err = %v", buf.Len(), err)
	}
}

type shortBackupWriter struct{}

func (shortBackupWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestBackupShortWrite(t *testing.T) {
	if err := writeBackupJSON(shortBackupWriter{}, &backupDocument{}, maxBackupBytes); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("short write: %v", err)
	}
}
