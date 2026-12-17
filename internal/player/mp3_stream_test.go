package player

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"musicforev/internal/cache"
)

// testMP3FrameBytes is a whole MPEG-1 Layer III frame at 128 kbps, 44.1 kHz,
// no padding: 144 * 128000 / 44100.
const testMP3FrameBytes = 417

// buildMP3Fixture writes an ID3v2 tag, a first frame carrying tag (Xing or
// Info with the frames, bytes and TOC fields) and frames more silent frames.
func buildMP3Fixture(frames int, tag string, withTOC bool) []byte {
	// 35 is the size of the tag NetEase serves: it shares bits with the
	// 10-byte header, which caught an early OR-vs-add mistake.
	id3Size := 35
	id3 := make([]byte, 10+id3Size)
	copy(id3, "ID3\x04\x00\x00")
	id3[6] = byte(id3Size >> 21 & 0x7f)
	id3[7] = byte(id3Size >> 14 & 0x7f)
	id3[8] = byte(id3Size >> 7 & 0x7f)
	id3[9] = byte(id3Size & 0x7f)

	frame := func() []byte {
		b := make([]byte, testMP3FrameBytes)
		b[0], b[1], b[2], b[3] = 0xFF, 0xFB, 0x90, 0x00
		return b
	}

	first := frame()
	copy(first[36:], tag)
	flags := uint32(1 | 2)
	if withTOC {
		flags |= 4
	}
	binary.BigEndian.PutUint32(first[40:], flags)
	binary.BigEndian.PutUint32(first[44:], uint32(frames))
	binary.BigEndian.PutUint32(first[48:], uint32(testMP3FrameBytes*(frames+1)))
	if withTOC {
		for i := 0; i < 100; i++ {
			first[52+i] = byte(i * 255 / 99)
		}
	}

	out := append(id3, first...)
	for i := 0; i < frames; i++ {
		out = append(out, frame()...)
	}
	return out
}

func TestParseMP3Header(t *testing.T) {
	cases := []struct {
		name       string
		head       []byte
		ok         bool
		bitrate    int
		rate       int
		frameBytes int
		samples    int
	}{
		{"mpeg1 stereo 128", []byte{0xFF, 0xFB, 0x90, 0x00}, true, 128000, 44100, 417, 1152},
		{"mpeg1 stereo 320 padded", []byte{0xFF, 0xFB, 0xE2, 0x00}, true, 320000, 44100, 1045, 1152},
		{"mpeg2 stereo 64", []byte{0xFF, 0xF3, 0x80, 0x00}, true, 64000, 22050, 208, 576},
		{"mpeg2.5 mono 48", []byte{0xFF, 0xE3, 0x60, 0xC0}, true, 48000, 11025, 313, 576},
		{"not a sync", []byte{0x00, 0xFB, 0x90, 0x00}, false, 0, 0, 0, 0},
		{"free bitrate", []byte{0xFF, 0xFB, 0x00, 0x00}, false, 0, 0, 0, 0},
		{"layer ii", []byte{0xFF, 0xFD, 0x90, 0x00}, false, 0, 0, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, ok := parseMP3Header(tc.head)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if !ok {
				return
			}
			if h.bitrate != tc.bitrate || h.sampleRate != tc.rate || h.frameBytes != tc.frameBytes || h.samplesPerFrame != tc.samples {
				t.Fatalf("header = %+v, want bitrate %d rate %d frame %d samples %d",
					h, tc.bitrate, tc.rate, tc.frameBytes, tc.samples)
			}
		})
	}
}

func TestStreamingMP3DecoderReadsXingInfo(t *testing.T) {
	const frames = 10
	fixture := buildMP3Fixture(frames, "Info", true)
	r := bytes.NewReader(fixture)
	dec, err := newStreamingMP3Decoder(r, int64(len(fixture)))
	if err != nil {
		t.Fatalf("newStreamingMP3Decoder: %v", err)
	}
	if !dec.cbr {
		t.Fatalf("Info tag not treated as CBR")
	}
	if got, want := dec.Len(), int64(frames*1152); got != want {
		t.Fatalf("Len = %d, want %d", got, want)
	}
	if dec.SampleRate() != 44100 || dec.Channels() != 2 {
		t.Fatalf("format = %d Hz, %d ch", dec.SampleRate(), dec.Channels())
	}

	// The tag frame is a real (silent) frame, so decoding from the stream
	// start yields one more frame of samples than the tag counts.
	total := decodeAll(t, dec)
	if want := (frames + 1) * 1152 * 2; total != want {
		t.Fatalf("decoded %d samples, want %d", total, want)
	}
}

func TestStreamingMP3DecoderVBRTOC(t *testing.T) {
	const frames = 10
	fixture := buildMP3Fixture(frames, "Xing", true)
	r := bytes.NewReader(fixture)
	dec, err := newStreamingMP3Decoder(r, int64(len(fixture)))
	if err != nil {
		t.Fatalf("newStreamingMP3Decoder: %v", err)
	}
	if dec.cbr || !dec.hasTOC {
		t.Fatalf("Xing tag: cbr=%v hasTOC=%v", dec.cbr, dec.hasTOC)
	}
	if got, want := dec.Len(), int64(frames*1152); got != want {
		t.Fatalf("Len = %d, want %d", got, want)
	}
	if off := dec.byteForSample(0); off != dec.audioStart {
		t.Fatalf("byteForSample(0) = %d, want %d", off, dec.audioStart)
	}
	mid := dec.byteForSample(dec.totalSamples / 2)
	if mid <= dec.audioStart || mid >= dec.audioStart+dec.audioBytes {
		t.Fatalf("byteForSample(mid) = %d outside [%d, %d)", mid, dec.audioStart, dec.audioStart+dec.audioBytes)
	}
	if late := dec.byteForSample(dec.totalSamples * 9 / 10); late <= mid {
		t.Fatalf("byteForSample not monotonic: %d then %d", mid, late)
	}
	if tail := dec.byteForSample(dec.totalSamples * 999 / 1000); tail >= dec.audioStart+dec.audioBytes {
		t.Fatalf("byteForSample(99.9%%) = %d, want before %d", tail, dec.audioStart+dec.audioBytes)
	}
}

func TestStreamingMP3DecoderCBRWithoutTag(t *testing.T) {
	// No Xing/Info tag: the decoder estimates the duration from the bitrate
	// and maps seeks the same way.
	const frames = 10
	fixture := buildMP3Fixture(frames, "Nope", false)
	r := bytes.NewReader(fixture)
	dec, err := newStreamingMP3Decoder(r, int64(len(fixture)))
	if err != nil {
		t.Fatalf("newStreamingMP3Decoder: %v", err)
	}
	if dec.hasTOC {
		t.Fatalf("fixture without TOC reported one")
	}
	audioBytes := int64(len(fixture)) - dec.audioStart
	wantSamples := audioBytes * 8 * 44100 / 128000
	if got := dec.Len(); got != wantSamples {
		t.Fatalf("Len = %d, want %d", got, wantSamples)
	}
	if got := decodeAll(t, dec); got != (frames+1)*1152*2 {
		t.Fatalf("decoded %d samples, want %d", got, (frames+1)*1152*2)
	}
}

func TestStreamingMP3DecoderSeek(t *testing.T) {
	const frames = 20
	fixture := buildMP3Fixture(frames, "Info", true)
	r := bytes.NewReader(fixture)
	dec, err := newStreamingMP3Decoder(r, int64(len(fixture)))
	if err != nil {
		t.Fatalf("newStreamingMP3Decoder: %v", err)
	}
	target := int64(10 * 1152)
	if err := dec.SetPosition(target); err != nil {
		t.Fatalf("SetPosition: %v", err)
	}
	if got, want := decodeAll(t, dec), (frames+1-10)*1152*2; got != want {
		t.Fatalf("decoded %d samples after seek, want %d", got, want)
	}
	if err := dec.SetPosition(dec.Len()); err != nil {
		t.Fatal(err)
	}
	if got := decodeAll(t, dec); got != 0 {
		t.Fatalf("seek to end replayed %d samples", got)
	}

	if err := dec.SetPosition(0); err != nil {
		t.Fatalf("SetPosition(0): %v", err)
	}
	if got := decodeAll(t, dec); got != (frames+1)*1152*2 {
		t.Fatalf("decoded %d samples after rewinding, want %d", got, (frames+1)*1152*2)
	}
}

// The landing frame borrows the preceding frame's last byte. Decoding
// just the landing frame reads different Huffman bits and loses the tone.
func TestStreamingMP3SeekMatchesContinuousPCM(t *testing.T) {
	const samples, frames = 1152, 64
	fixture := buildMP3Fixture(frames, "Info", true)
	audioStart := len(fixture) - (frames+1)*testMP3FrameBytes
	for _, index := range []int{1, 24, 60} {
		off := audioStart + index*testMP3FrameBytes
		fixture[off-1] = 0x40 // table 1: one positive coefficient (010)
		frame := fixture[off:]
		frame[5] = 0x80                  // main_data_begin = 1
		frame[7] = 3                     // part2_3_length
		frame[9], frame[11] = 0xe3, 0x20 // big_values=1, global_gain=198, table_select=1
		frame[36] = 0xff                 // wrong data if the reservoir is empty
	}
	dec, err := newStreamingMP3Decoder(bytes.NewReader(fixture), int64(len(fixture)))
	if err != nil {
		t.Fatal(err)
	}
	pcm := make([]float32, (frames+1)*samples*2)
	if n, err := dec.Read(pcm); err != nil || n != len(pcm) {
		t.Fatal(n, err)
	}
	buf := make([]float32, samples*2)
	for _, pos := range []int{24 * samples, 60*samples + 211, samples + 99, 24*samples + 17, 0} {
		want := pcm[pos*2 : pos*2+len(buf)]
		if pos != 0 && slices.Max(want) == 0 {
			t.Fatalf("silent test signal at %d", pos)
		}
		if err := dec.SetPosition(int64(pos)); err != nil {
			t.Fatal(err)
		}
		if n, err := dec.Read(buf); err != nil || n != len(buf) {
			t.Fatal(n, err)
		}
		if !slices.Equal(buf, want) {
			t.Errorf("seek to %d differs from continuous playback", pos)
		}
	}
}

func TestDecodeMediaStreamPicksDecoder(t *testing.T) {
	fixture := buildMP3Fixture(4, "Info", true)
	dec, name, err := decodeMediaStream(sizedReader{bytes.NewReader(fixture), int64(len(fixture))})
	if err != nil {
		t.Fatalf("decodeMediaStream: %v", err)
	}
	if name != "mp3" {
		t.Fatalf("format = %q, want mp3", name)
	}
	if _, ok := dec.(*streamingMP3Decoder); !ok {
		t.Fatalf("decoder = %T, want *streamingMP3Decoder", dec)
	}

	// A stream that is not MP3 falls back to MyGo's decoder.
	garbage := sizedReader{bytes.NewReader(bytes.Repeat([]byte{0x13}, 64)), 64}
	if _, _, err := decodeMediaStream(garbage); err == nil {
		t.Fatalf("decodeMediaStream accepted garbage")
	}
}

type sizedReader struct {
	*bytes.Reader
	size int64
}

func (r sizedReader) TotalSize() int64 { return r.size }

func decodeAll(t *testing.T, dec interface {
	Read([]float32) (int, error)
}) int {
	t.Helper()
	buf := make([]float32, 2048*2)
	total := 0
	for {
		n, err := dec.Read(buf)
		total += n
		if err == io.EOF {
			return total
		}
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if n == 0 {
			t.Fatalf("Read made no progress")
		}
	}
}

// TestStreamingMP3DecoderLiveStream measures the real path against a remote
// MP3: the cache probe, decoder construction (which no longer scans the file)
// and decoding, plus a seek into the middle. Set MFE_LIVE_DECODE=1 and
// MFE_LIVE_AUDIO_URL to a playable MP3 URL to run it.
func TestStreamingMP3DecoderLiveStream(t *testing.T) {
	if os.Getenv("MFE_LIVE_DECODE") != "1" {
		t.Skip("set MFE_LIVE_DECODE=1 to measure a live stream")
	}
	url := strings.TrimSpace(os.Getenv("MFE_LIVE_AUDIO_URL"))
	if url == "" {
		t.Fatal("MFE_LIVE_AUDIO_URL is empty")
	}
	mgr, err := cache.NewManager(t.TempDir(), 512<<20)
	if err != nil {
		t.Fatalf("cache manager: %v", err)
	}
	headers := http.Header{}
	headers.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/124.0.0.0 Safari/537.36 NeteaseMusicDesktop/3.1.17.204416")
	headers.Set("Referer", "https://music.163.com/")

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	start := time.Now()
	stream, err := mgr.Open(ctx, cache.FetchRequest{CacheKey: "live-mp3", URL: url, Headers: headers})
	if err != nil {
		t.Fatalf("cache open: %v", err)
	}
	defer stream.Close()
	t.Logf("cache open: %v (size %d)", time.Since(start), stream.TotalSize())

	if probe, perr := newStreamingMP3Decoder(stream, stream.TotalSize()); perr != nil {
		t.Logf("streaming decoder probe failed: %v", perr)
	} else {
		t.Logf("streaming decoder probe: len=%d cbr=%v hasTOC=%v audioStart=%d", probe.Len(), probe.cbr, probe.hasTOC, probe.audioStart)
	}

	start = time.Now()
	dec, name, err := decodeMediaStream(stream)
	if err != nil {
		t.Fatalf("decoder: %v", err)
	}
	t.Logf("decodeMediaStream(%s): %v, len=%d samples (%.1fs)", name, time.Since(start), dec.Len(), float64(dec.Len())/float64(dec.SampleRate()))

	start = time.Now()
	buf := make([]float32, 4096)
	read := 0
	for read < dec.SampleRate()*2*4 && dec.Len() > 0 {
		n, err := dec.Read(buf)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		read += n
	}
	t.Logf("first %.1fs of audio decoded in %v", float64(read)/float64(dec.Channels())/float64(dec.SampleRate()), time.Since(start))

	if seek := dec.Len() / 2; seek > 0 {
		start = time.Now()
		if err := dec.SetPosition(seek); err != nil {
			t.Fatalf("seek: %v", err)
		}
		if n, err := dec.Read(buf); err != nil || n == 0 {
			t.Fatalf("read after seek: n=%d err=%v", n, err)
		}
		t.Logf("seek to %.1fs and decode: %v", float64(seek)/float64(dec.SampleRate()), time.Since(start))
	}
}
