package player

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"

	"github.com/egoist/mygo/audio"
	gomp3 "github.com/hajimehoshi/go-mp3"
)

// MyGo's MP3 decoder builds its frame index by reading the whole file before it
// returns. On a remote 12 MB track that delays the first sound by ten seconds.
// streamingMP3Decoder reads only the Xing/Info header (frame count, byte count
// and seek table) and starts decoding at once; seeks use the CBR bitrate or
// that table instead of a full scan.
const (
	mp3Channels      = 2
	mp3PCMFrameBytes = 4 // go-mp3 emits 16-bit stereo
	mp3ProbeBytes    = 2 << 10
	mp3ResyncBytes   = 32 << 10
)

var (
	errNotMP3     = errors.New("player: not an MP3 stream")
	errBadMP3Data = errors.New("player: bad MP3 frame")
)

type streamingMP3Decoder struct {
	r          io.ReadSeeker
	audioStart int64
	audioBytes int64
	totalBytes int64

	sampleRate      int
	samplesPerFrame int
	frameBytes      int
	bitrate         int
	cbr             bool

	totalSamples int64 // -1 when the stream does not say
	toc          [100]byte
	hasTOC       bool

	dec *gomp3.Decoder
	buf []byte
}

type mp3Header struct {
	version         int // 1, 2 or 25
	bitrate         int // bits per second
	sampleRate      int
	channels        int
	frameBytes      int
	samplesPerFrame int
}

// decodeMediaStream picks the decoder for r. Cache streams, which know their
// total size, get the streaming MP3 decoder; anything else, and any MP3 it
// cannot parse, goes through MyGo's decoder so behaviour stays unchanged.
func decodeMediaStream(r io.ReadSeeker) (audio.Decoder, string, error) {
	sized, ok := r.(interface{ TotalSize() int64 })
	if !ok {
		return audio.NewDecoder(r)
	}
	if dec, err := newStreamingMP3Decoder(r, sized.TotalSize()); err == nil {
		return dec, "mp3", nil
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	return audio.NewDecoder(r)
}

func newStreamingMP3Decoder(r io.ReadSeeker, totalBytes int64) (*streamingMP3Decoder, error) {
	if totalBytes <= 0 {
		size, err := r.Seek(0, io.SeekEnd)
		if err != nil {
			return nil, errNotMP3
		}
		totalBytes = size
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, errNotMP3
	}
	head := make([]byte, 10)
	n, _ := io.ReadFull(r, head)
	if n < 4 || totalBytes <= 0 {
		return nil, errNotMP3
	}
	audioStart := int64(0)
	if n == 10 && string(head[:3]) == "ID3" {
		size := int64(head[6]&0x7f)<<21 | int64(head[7]&0x7f)<<14 | int64(head[8]&0x7f)<<7 | int64(head[9]&0x7f)
		audioStart = 10 + size
	}
	if audioStart >= totalBytes {
		return nil, errNotMP3
	}
	probe := make([]byte, mp3ProbeBytes)
	if _, err := r.Seek(audioStart, io.SeekStart); err != nil {
		return nil, errNotMP3
	}
	m, _ := io.ReadFull(r, probe)
	header, ok := parseMP3Header(probe[:m])
	if !ok {
		return nil, errNotMP3
	}

	d := &streamingMP3Decoder{
		r:               r,
		audioStart:      audioStart,
		audioBytes:      totalBytes - audioStart,
		totalBytes:      totalBytes,
		sampleRate:      header.sampleRate,
		samplesPerFrame: header.samplesPerFrame,
		frameBytes:      header.frameBytes,
		bitrate:         header.bitrate,
		totalSamples:    -1,
	}
	d.readXing(probe[:m], header)
	if d.totalSamples <= 0 && d.bitrate > 0 {
		// No Xing frame count: a CBR file's duration follows from its size.
		d.totalSamples = d.audioBytes * 8 * int64(d.sampleRate) / int64(d.bitrate)
	}
	if err := d.openAt(audioStart); err != nil {
		return nil, errNotMP3
	}
	return d, nil
}

// readXing parses the Xing/Info header that follows the first frame's side
// information. Info is what LAME writes for CBR files; both carry the frame
// count, byte count and the 100-entry seek table.
func (d *streamingMP3Decoder) readXing(probe []byte, header mp3Header) {
	off := xingOffset(header)
	if off+8 > len(probe) {
		return
	}
	tag := string(probe[off : off+4])
	if tag != "Xing" && tag != "Info" {
		return
	}
	// Info marks a CBR file, where the bitrate maps time to bytes more
	// accurately than the quantised TOC.
	d.cbr = tag == "Info"
	flags := binary.BigEndian.Uint32(probe[off+4:])
	pos := off + 8
	if flags&1 != 0 && pos+4 <= len(probe) {
		frames := int64(binary.BigEndian.Uint32(probe[pos:]))
		if frames > 0 {
			d.totalSamples = frames * int64(header.samplesPerFrame)
		}
		pos += 4
	}
	if flags&2 != 0 && pos+4 <= len(probe) {
		if n := int64(binary.BigEndian.Uint32(probe[pos:])); n > 0 {
			d.audioBytes = n
			if d.audioBytes > d.totalBytes-d.audioStart {
				d.audioBytes = d.totalBytes - d.audioStart
			}
		}
		pos += 4
	}
	if flags&4 != 0 && pos+100 <= len(probe) {
		copy(d.toc[:], probe[pos:pos+100])
		d.hasTOC = true
	}
}

// xingOffset is where the Xing/Info tag starts: after the frame header and
// its side information.
func xingOffset(h mp3Header) int {
	side := 32
	if h.version == 1 {
		if h.channels == 1 {
			side = 17
		}
	} else if h.channels == 1 {
		side = 9
	} else {
		side = 17
	}
	return 4 + side
}

func (d *streamingMP3Decoder) SampleRate() int { return d.sampleRate }
func (d *streamingMP3Decoder) Channels() int   { return mp3Channels }

func (d *streamingMP3Decoder) Len() int64 {
	if d.totalSamples <= 0 {
		return -1
	}
	return d.totalSamples
}

// SetPosition restarts the decoder at the byte the seek table (or the CBR
// bitrate) gives for the requested sample, resynchronising on a frame header.
func (d *streamingMP3Decoder) SetPosition(frame int64) error {
	if frame < 0 {
		frame = 0
	}
	if d.totalSamples > 0 && frame > d.totalSamples {
		frame = d.totalSamples
	}
	off := d.byteForSample(frame)
	if frame > 0 {
		// Start half a frame early so resynchronising lands on the frame
		// holding the target rather than the one after it.
		look := int64(d.frameBytes) / 2
		if look < 128 {
			look = 128
		}
		if look > 4<<10 {
			look = 4 << 10
		}
		off -= look
	}
	return d.openAt(off)
}

// byteForSample maps a playhead to a byte offset. CBR files use the bitrate;
// VBR files interpolate the TOC, whose entries are byte positions at each
// percent of the duration on a 0-255 scale.
func (d *streamingMP3Decoder) byteForSample(sample int64) int64 {
	if sample <= 0 || d.audioBytes <= 0 {
		return d.audioStart
	}
	if !d.cbr && d.hasTOC && d.totalSamples > 0 {
		frac := float64(sample) / float64(d.totalSamples)
		if frac >= 1 {
			return d.audioStart + d.audioBytes
		}
		pos := frac * 100
		i := int(pos)
		if i < 0 {
			i = 0
		}
		f := 0.0
		if i >= 99 {
			// The last entry is the end of the TOC: don't extrapolate past it.
			i, f = 98, 1
		} else {
			f = pos - float64(i)
		}
		a := float64(d.toc[i])
		b := float64(d.toc[i+1])
		rel := (a + (b-a)*f) / 256
		if rel < 0 {
			rel = 0
		}
		if rel > 1 {
			rel = 1
		}
		return d.audioStart + int64(rel*float64(d.audioBytes))
	}
	if d.bitrate > 0 {
		off := sample * int64(d.bitrate) / 8 / int64(d.sampleRate)
		if off >= d.audioBytes {
			off = d.audioBytes - 1
		}
		if off < 0 {
			off = 0
		}
		return d.audioStart + off
	}
	return d.audioStart
}

// openAt seeks the source to off, finds a frame header there and decodes from
// it. go-mp3 is given a reader without Seek so it does not index the file.
func (d *streamingMP3Decoder) openAt(off int64) (err error) {
	defer func() {
		if recover() != nil {
			d.dec = nil
			err = errBadMP3Data
		}
	}()
	if off < d.audioStart {
		off = d.audioStart
	}
	limit := d.audioStart + d.audioBytes
	if d.totalBytes > 0 && limit > d.totalBytes {
		limit = d.totalBytes
	}
	if off >= limit {
		off = limit - 1
	}
	if off < 0 {
		off = 0
	}
	if _, err := d.r.Seek(off, io.SeekStart); err != nil {
		return err
	}
	window := make([]byte, mp3ResyncBytes)
	n, _ := io.ReadFull(d.r, window)
	idx := findMP3Frame(window[:n], d.sampleRate)
	if idx < 0 {
		return errNotMP3
	}
	body := io.MultiReader(bytes.NewReader(window[idx:n]), d.r)
	dec, err := gomp3.NewDecoder(readerOnly{body})
	if err != nil {
		return err
	}
	d.dec = dec
	return nil
}

type readerOnly struct{ r io.Reader }

func (r readerOnly) Read(p []byte) (int, error) { return r.r.Read(p) }

// findMP3Frame returns the offset of the first frame header that matches the
// stream's sample rate and, when the following header is in the window, is
// confirmed by it.
func findMP3Frame(b []byte, sampleRate int) int {
	for i := 0; i+4 <= len(b); i++ {
		if b[i] != 0xFF || b[i+1]&0xE0 != 0xE0 {
			continue
		}
		h, ok := parseMP3Header(b[i:])
		if !ok || h.sampleRate != sampleRate {
			continue
		}
		if i+h.frameBytes+4 <= len(b) {
			next, ok := parseMP3Header(b[i+h.frameBytes:])
			if !ok || next.sampleRate != sampleRate {
				continue
			}
		}
		return i
	}
	return -1
}

// parseMP3Header reads an MPEG-1/2/2.5 Layer III frame header.
func parseMP3Header(b []byte) (mp3Header, bool) {
	var h mp3Header
	if len(b) < 4 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return h, false
	}
	version := int(b[1]>>3) & 3
	layer := int(b[1]>>1) & 3
	bitrateIdx := int(b[2] >> 4)
	sampleIdx := int(b[2]>>2) & 3
	padding := int(b[2]>>1) & 1
	channels := 2
	if int(b[3]>>6)&3 == 3 {
		channels = 1
	}
	switch version {
	case 3:
		h.version = 1
	case 2:
		h.version = 2
	case 0:
		h.version = 25
	default:
		return h, false
	}
	// Layer III only: the other layers are not what streaming services serve.
	if layer != 1 || bitrateIdx == 0 || bitrateIdx == 15 || sampleIdx == 3 {
		return h, false
	}
	var bitrates [14]int
	var rates [3]int
	if h.version == 1 {
		bitrates = [14]int{32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
		rates = [3]int{44100, 48000, 32000}
		h.samplesPerFrame = 1152
		h.frameBytes = 144*bitrates[bitrateIdx-1]*1000/rates[sampleIdx] + padding
	} else {
		bitrates = [14]int{8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
		if h.version == 2 {
			rates = [3]int{22050, 24000, 16000}
		} else {
			rates = [3]int{11025, 12000, 8000}
		}
		h.samplesPerFrame = 576
		h.frameBytes = 72*bitrates[bitrateIdx-1]*1000/rates[sampleIdx] + padding
	}
	h.bitrate = bitrates[bitrateIdx-1] * 1000
	h.sampleRate = rates[sampleIdx]
	h.channels = channels
	return h, h.frameBytes > 4
}

// Read decodes PCM through go-mp3 and converts it to MyGo's float samples.
func (d *streamingMP3Decoder) Read(dst []float32) (n int, err error) {
	defer func() {
		if recover() != nil {
			n, err = 0, errBadMP3Data
		}
	}()
	if d.dec == nil {
		return 0, io.EOF
	}
	want := len(dst) / mp3Channels * mp3PCMFrameBytes
	if want == 0 {
		return 0, nil
	}
	if cap(d.buf) < want {
		d.buf = make([]byte, want)
	}
	b := d.buf[:want]
	got, err := io.ReadFull(d.dec, b)
	got -= got % mp3PCMFrameBytes
	for i := 0; i < got/2; i++ {
		dst[i] = float32(int16(binary.LittleEndian.Uint16(b[2*i:]))) / (1 << 15)
	}
	if got > 0 {
		// Keep what was decoded, and defer an ordinary end of the file to
		// the next read as MyGo's own MP3 adapter does.
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return got / 2, err
		}
		return got / 2, nil
	}
	if err == io.ErrUnexpectedEOF {
		err = io.EOF
	}
	return 0, err
}
