package source

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func buildTestWAV(sampleRate, numFrames int) []byte {
	dataSize := numFrames * 2 // mono 16-bit PCM
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))            // PCM
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))            // channels
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))   // sample rate
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2)) // byte rate
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))            // block align
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))           // bits per sample
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataSize))
	buf.Write(make([]byte, dataSize))
	return buf.Bytes()
}

func buildID3v23Frame(id string, body []byte) []byte {
	var buf bytes.Buffer
	buf.WriteString(id)
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(body)))
	_ = binary.Write(&buf, binary.BigEndian, uint16(0))
	buf.Write(body)
	return buf.Bytes()
}

func buildTestMP3WithID3() []byte {
	var frames bytes.Buffer
	frames.Write(buildID3v23Frame("TIT2", append([]byte{3}, []byte("Shiori")...)))
	frames.Write(buildID3v23Frame("TPE1", append([]byte{3}, []byte("MyGO!!!!!")...)))
	frames.Write(buildID3v23Frame("TALB", append([]byte{3}, []byte("Meisekiha")...)))
	txxx := append([]byte{3}, []byte("REPLAYGAIN_TRACK_GAIN\x00-4.25 dB")...)
	frames.Write(buildID3v23Frame("TXXX", txxx))

	sz := frames.Len()
	var hdr [10]byte
	copy(hdr[:3], "ID3")
	hdr[3] = 3
	hdr[6] = byte((sz >> 21) & 0x7F)
	hdr[7] = byte((sz >> 14) & 0x7F)
	hdr[8] = byte((sz >> 7) & 0x7F)
	hdr[9] = byte(sz & 0x7F)
	return append(hdr[:], frames.Bytes()...)
}

func TestLocalProviderScanTagsCoverAndOpen(t *testing.T) {
	musicDir := filepath.Join(t.TempDir(), "Acoustic Sessions")
	coversDir := filepath.Join(t.TempDir(), "covers")
	if err := os.MkdirAll(musicDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(musicDir, "tone.wav"), buildTestWAV(48000, 48000), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(musicDir, "song.mp3"), buildTestMP3WithID3(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(musicDir, "cover.png"), []byte{0x89, 'P', 'N', 'G', 1, 2, 3}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(musicDir, "notes.txt"), []byte("ignore"), 0o644); err != nil {
		t.Fatal(err)
	}

	lp := NewLocalProvider(true)
	res, err := lp.ScanFolders(context.Background(), []string{musicDir}, coversDir)
	if err != nil {
		t.Fatalf("ScanFolders: %v", err)
	}
	if len(res.Tracks) != 2 {
		t.Fatalf("expected 2 tracks, got %d: %+v", len(res.Tracks), res.Tracks)
	}
	byTitle := map[string]int{}
	for i, tr := range res.Tracks {
		byTitle[tr.Title] = i
		if tr.CoverRef == "" {
			t.Errorf("expected folder cover assigned for %s", tr.Title)
		}
	}
	wavIdx, ok := byTitle["tone"]
	if !ok || res.Tracks[wavIdx].DurationMS != 1000 || res.Tracks[wavIdx].Album != "Acoustic Sessions" {
		t.Fatalf("unexpected wav track: %+v", res.Tracks)
	}
	mp3Idx, ok := byTitle["Shiori"]
	if !ok || res.Tracks[mp3Idx].Artist != "MyGO!!!!!" || res.Tracks[mp3Idx].ReplayGainDB != -4.25 {
		t.Fatalf("unexpected mp3 track: %+v", res.Tracks)
	}

	reg := NewRegistry()
	reg.Register(lp)
	h, err := reg.OpenStream(context.Background(), res.Tracks[wavIdx])
	if err != nil {
		t.Fatalf("OpenStream: %v", err)
	}
	defer h.Close()
	if h.BufferedRatio() != 1 || h.ContentSize <= 44 {
		t.Fatalf("unexpected handle: size=%d buf=%v", h.ContentSize, h.BufferedRatio())
	}
}

func TestExtractEmbeddedID3v2USLTLyrics(t *testing.T) {
	dir := t.TempDir()
	lrcText := "[00:08.00]思念的季节我独自悲伤\n[00:12.50]可一夜秋风凉"
	// USLT payload: encoding(3=UTF-8) + lang("zho") + empty desc(0x00) + lyrics text.
	payload := append([]byte{3, 'z', 'h', 'o', 0}, []byte(lrcText)...)
	frame := make([]byte, 10+len(payload))
	copy(frame[0:4], "USLT")
	frame[4] = byte(len(payload) >> 24)
	frame[5] = byte(len(payload) >> 16)
	frame[6] = byte(len(payload) >> 8)
	frame[7] = byte(len(payload))
	copy(frame[10:], payload)

	tagSize := len(frame)
	hdr := []byte{
		'I', 'D', '3', 3, 0, 0,
		byte((tagSize >> 21) & 0x7F),
		byte((tagSize >> 14) & 0x7F),
		byte((tagSize >> 7) & 0x7F),
		byte(tagSize & 0x7F),
	}
	mp3Path := filepath.Join(dir, "embedded.mp3")
	if err := os.WriteFile(mp3Path, append(hdr, frame...), 0o600); err != nil {
		t.Fatalf("write embedded mp3: %v", err)
	}
	got := ExtractEmbeddedLyrics(mp3Path)
	if got != lrcText {
		t.Fatalf("ExtractEmbeddedLyrics() = %q, want %q", got, lrcText)
	}
}

func TestLocalScanPerSongCoverBeforeFolder(t *testing.T) {
	dir, covers := t.TempDir(), t.TempDir()
	for file, raw := range map[string][]byte{"one.wav": buildTestWAV(8000, 1), "two.wav": buildTestWAV(8000, 1), "one.png": []byte("first"), "cover.jpg": []byte("other")} {
		if err := os.WriteFile(filepath.Join(dir, file), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := NewLocalProvider(true).ScanFolders(t.Context(), []string{dir}, covers)
	if err != nil || len(result.Tracks) != 2 {
		t.Fatalf("tracks=%d err=%v", len(result.Tracks), err)
	}
	for _, tr := range result.Tracks {
		raw, err := os.ReadFile(filepath.Join(covers, tr.CoverRef))
		if err != nil || string(raw) != map[string]string{"one": "first", "two": "other"}[tr.Title] {
			t.Fatalf("wrong art for %s: %q %v", tr.Title, raw, err)
		}
	}
}
