package source

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"

	mygomp4 "github.com/egoist/mygo/audio/mp4"
)

type parsedTags struct {
	title        string
	artist       string
	album        string
	albumArtist  string
	durationMS   int64
	replayGainDB float64
	codec        string
	decodable    bool
	coverData    []byte
	coverExt     string
	lyrics       string
}

// ExtractEmbeddedLyrics reads embedded USLT / Vorbis LYRICS / MP4 ©lyr text from a local audio file if present.
func ExtractEmbeddedLyrics(path string) string {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		return ""
	}
	ext := strings.ToLower(filepath.Ext(path))
	return strings.TrimSpace(readAudioTags(path, ext, info.Size()).lyrics)
}

func readAudioTags(path, ext string, size int64) parsedTags {
	out := parsedTags{decodable: true}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()

	switch ext {
	case ".wav":
		out.codec = "wav"
		out.durationMS = readWAVDurationMS(f)
	case ".flac":
		out.codec = "flac"
		readFLACTags(f, &out)
	case ".mp3":
		out.codec = "mp3"
		readID3v2Tags(f, &out)
	case ".aac":
		out.codec = "aac"
		readID3v2Tags(f, &out)
	case ".ogg":
		out.codec = "vorbis"
		readOggVorbisTags(f, size, &out)
	case ".m4a", ".mp4":
		readMP4Tags(f, size, &out)
	}
	return out
}

// PersistCoverBytes atomically stores cover bytes in coversDir and returns the cache filename.
// Identical bytes deduplicate to the same content-addressed name.
func PersistCoverBytes(coversDir string, data []byte, ext string) string {
	if len(data) == 0 || len(data) > 16*1024*1024 || coversDir == "" {
		return ""
	}
	if ext == "" {
		if bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G'}) {
			ext = ".png"
		} else {
			ext = ".jpg"
		}
	}
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:8]) + ext
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		return ""
	}
	dst := filepath.Join(coversDir, name)
	if info, err := os.Lstat(dst); err == nil && info.Mode().IsRegular() && info.Size() == int64(len(data)) {
		return name
	}
	tmp, err := os.CreateTemp(coversDir, ".cover-*.tmp")
	if err != nil {
		return ""
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return ""
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return ""
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		_ = os.Remove(tmpPath)
		return ""
	}
	return name
}

func findFolderCover(dir string) string {
	for _, candidate := range []string{"cover.jpg", "cover.jpeg", "cover.png", "folder.jpg", "folder.png", "front.jpg", "front.png"} {
		full := filepath.Join(dir, candidate)
		if info, err := os.Stat(full); err == nil && info.Mode().IsRegular() {
			return full
		}
	}
	return ""
}

func readWAVDurationMS(f *os.File) int64 {
	var riff [12]byte
	if _, err := io.ReadFull(f, riff[:]); err != nil || string(riff[:4]) != "RIFF" || string(riff[8:12]) != "WAVE" {
		return 0
	}
	var byteRate uint32
	var dataSize uint32
	var hdr [8]byte
	for {
		if _, err := io.ReadFull(f, hdr[:]); err != nil {
			break
		}
		id := string(hdr[:4])
		sz := binary.LittleEndian.Uint32(hdr[4:8])
		switch id {
		case "fmt ":
			if sz >= 16 {
				buf := make([]byte, 16)
				if _, err := io.ReadFull(f, buf); err == nil {
					byteRate = binary.LittleEndian.Uint32(buf[8:12])
				}
				_, _ = f.Seek(int64(sz-16), io.SeekCurrent)
			} else {
				_, _ = f.Seek(int64(sz), io.SeekCurrent)
			}
		case "data":
			dataSize = sz
			_, _ = f.Seek(int64(sz), io.SeekCurrent)
		default:
			_, _ = f.Seek(int64(sz), io.SeekCurrent)
		}
		if sz%2 == 1 {
			_, _ = f.Seek(1, io.SeekCurrent)
		}
		if byteRate > 0 && dataSize > 0 {
			return int64(float64(dataSize) / float64(byteRate) * 1000)
		}
	}
	return 0
}

func readFLACTags(f *os.File, out *parsedTags) {
	var sig [4]byte
	if _, err := io.ReadFull(f, sig[:]); err != nil {
		return
	}
	if string(sig[:3]) == "ID3" {
		_, _ = f.Seek(0, io.SeekStart)
		skipID3v2(f)
		if _, err := io.ReadFull(f, sig[:]); err != nil {
			return
		}
	}
	if string(sig[:]) != "fLaC" {
		return
	}
	var hdr [4]byte
	for {
		if _, err := io.ReadFull(f, hdr[:]); err != nil {
			return
		}
		last := hdr[0]&0x80 != 0
		blockType := hdr[0] & 0x7F
		length := int64(hdr[1])<<16 | int64(hdr[2])<<8 | int64(hdr[3])
		if length > 16*1024*1024 {
			_, _ = f.Seek(length, io.SeekCurrent)
		} else {
			switch blockType {
			case 0: // STREAMINFO
				if length >= 18 {
					buf := make([]byte, length)
					if _, err := io.ReadFull(f, buf); err == nil {
						sampleRate := uint32(buf[10])<<12 | uint32(buf[11])<<4 | uint32(buf[12])>>4
						totalSamples := uint64(buf[13]&0x0F)<<32 | uint64(buf[14])<<24 | uint64(buf[15])<<16 | uint64(buf[16])<<8 | uint64(buf[17])
						if sampleRate > 0 && totalSamples > 0 {
							out.durationMS = int64(totalSamples * 1000 / uint64(sampleRate))
						}
					}
				} else {
					_, _ = f.Seek(length, io.SeekCurrent)
				}
			case 4: // VORBIS_COMMENT
				buf := make([]byte, length)
				if _, err := io.ReadFull(f, buf); err == nil {
					parseVorbisComments(buf, out)
				}
			case 6: // PICTURE
				if len(out.coverData) == 0 {
					buf := make([]byte, length)
					if _, err := io.ReadFull(f, buf); err == nil {
						parseFLACPicture(buf, out)
					}
				} else {
					_, _ = f.Seek(length, io.SeekCurrent)
				}
			default:
				_, _ = f.Seek(length, io.SeekCurrent)
			}
		}
		if last {
			return
		}
	}
}

func parseVorbisComments(data []byte, out *parsedTags) {
	pos := 0
	if len(data) < 8 {
		return
	}
	vendorLen := int(binary.LittleEndian.Uint32(data[pos : pos+4]))
	pos += 4
	if vendorLen < 0 || pos+vendorLen+4 > len(data) {
		return
	}
	pos += vendorLen
	count := int(binary.LittleEndian.Uint32(data[pos : pos+4]))
	pos += 4
	for range count {
		if pos+4 > len(data) {
			return
		}
		n := int(binary.LittleEndian.Uint32(data[pos : pos+4]))
		pos += 4
		if n < 0 || pos+n > len(data) {
			return
		}
		entry := string(data[pos : pos+n])
		pos += n
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.ToUpper(strings.TrimSpace(k)) {
		case "TITLE":
			if out.title == "" {
				out.title = v
			}
		case "ARTIST":
			if out.artist == "" {
				out.artist = v
			}
		case "ALBUM":
			if out.album == "" {
				out.album = v
			}
		case "ALBUMARTIST", "ALBUM ARTIST":
			if out.albumArtist == "" {
				out.albumArtist = v
			}
		case "REPLAYGAIN_TRACK_GAIN":
			if g, ok := parseGainDB(v); ok {
				out.replayGainDB = g
			}
		case "LYRICS", "UNSYNCEDLYRICS", "UNSYNCED LYRICS":
			if out.lyrics == "" && v != "" {
				out.lyrics = v
			}
		}
	}
}

func parseFLACPicture(data []byte, out *parsedTags) {
	pos := 4 // skip picture type
	if pos+4 > len(data) {
		return
	}
	mimeLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4
	if mimeLen < 0 || pos+mimeLen+4 > len(data) {
		return
	}
	mime := strings.ToLower(string(data[pos : pos+mimeLen]))
	pos += mimeLen
	descLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4
	if descLen < 0 || pos+descLen+20 > len(data) {
		return
	}
	pos += descLen + 16 // skip width, height, depth, indexed colors
	imgLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4
	if imgLen <= 0 || pos+imgLen > len(data) {
		return
	}
	out.coverData = append([]byte(nil), data[pos:pos+imgLen]...)
	if strings.Contains(mime, "png") {
		out.coverExt = ".png"
	} else {
		out.coverExt = ".jpg"
	}
}

func readOggVorbisTags(f *os.File, fileSize int64, out *parsedTags) {
	var sampleRate uint32
	var packetBuf bytes.Buffer
	pagesRead := 0
	for pagesRead < 8 {
		hdr := make([]byte, 27)
		if _, err := io.ReadFull(f, hdr); err != nil || string(hdr[:4]) != "OggS" {
			break
		}
		segCount := int(hdr[26])
		segs := make([]byte, segCount)
		if _, err := io.ReadFull(f, segs); err != nil {
			break
		}
		var bodyLen int
		for _, s := range segs {
			bodyLen += int(s)
		}
		if bodyLen > 4*1024*1024 {
			break
		}
		body := make([]byte, bodyLen)
		if _, err := io.ReadFull(f, body); err != nil {
			break
		}
		packetBuf.Write(body)
		data := packetBuf.Bytes()
		if sampleRate == 0 && len(data) >= 16 && data[0] == 1 && string(data[1:7]) == "vorbis" {
			sampleRate = binary.LittleEndian.Uint32(data[12:16])
			packetBuf.Reset()
		} else if idx := bytes.Index(data, []byte{3, 'v', 'o', 'r', 'b', 'i', 's'}); idx >= 0 && (segCount == 0 || segs[segCount-1] < 255) {
			parseVorbisComments(data[idx+7:], out)
			break
		}
		pagesRead++
	}
	if sampleRate == 0 || fileSize <= 27 {
		return
	}
	tailSize := min(fileSize, int64(65536))
	tail := make([]byte, tailSize)
	if _, err := f.ReadAt(tail, fileSize-tailSize); err != nil {
		return
	}
	if idx := bytes.LastIndex(tail, []byte("OggS")); idx >= 0 && idx+14 <= len(tail) {
		granule := int64(binary.LittleEndian.Uint64(tail[idx+6 : idx+14]))
		if granule > 0 {
			out.durationMS = granule * 1000 / int64(sampleRate)
		}
	}
}

func skipID3v2(f *os.File) {
	var hdr [10]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil || string(hdr[:3]) != "ID3" {
		_, _ = f.Seek(0, io.SeekStart)
		return
	}
	size := syncsafe32(hdr[6:10])
	_, _ = f.Seek(10+int64(size), io.SeekStart)
}

func readID3v2Tags(f *os.File, out *parsedTags) {
	var hdr [10]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil || string(hdr[:3]) != "ID3" {
		return
	}
	ver := hdr[3]
	if ver != 3 && ver != 4 {
		return
	}
	tagSize := int(syncsafe32(hdr[6:10]))
	if tagSize <= 0 || tagSize > 16*1024*1024 {
		return
	}
	data := make([]byte, tagSize)
	if _, err := io.ReadFull(f, data); err != nil {
		return
	}
	pos := 0
	if hdr[5]&0x40 != 0 && len(data) >= 4 { // extended header
		extSize := int(binary.BigEndian.Uint32(data[:4]))
		if ver == 4 {
			extSize = int(syncsafe32(data[:4]))
		}
		if extSize > 0 && extSize < len(data) {
			pos = extSize
		}
	}
	for pos+10 <= len(data) {
		frameID := string(data[pos : pos+4])
		if frameID == "\x00\x00\x00\x00" {
			return
		}
		var size int
		if ver == 4 {
			size = int(syncsafe32(data[pos+4 : pos+8]))
		} else {
			size = int(binary.BigEndian.Uint32(data[pos+4 : pos+8]))
		}
		pos += 10
		if size <= 0 || pos+size > len(data) {
			return
		}
		payload := data[pos : pos+size]
		pos += size
		switch frameID {
		case "TIT2":
			out.title = decodeID3Text(payload)
		case "TPE1":
			out.artist = decodeID3Text(payload)
		case "TALB":
			out.album = decodeID3Text(payload)
		case "TPE2":
			out.albumArtist = decodeID3Text(payload)
		case "TXXX":
			parseID3TXXX(payload, out)
		case "USLT":
			if out.lyrics == "" {
				out.lyrics = parseID3USLT(payload)
			}
		case "APIC":
			if len(out.coverData) == 0 {
				parseID3APIC(payload, out)
			}
		}
	}
}

func syncsafe32(b []byte) uint32 {
	return uint32(b[0]&0x7F)<<21 | uint32(b[1]&0x7F)<<14 | uint32(b[2]&0x7F)<<7 | uint32(b[3]&0x7F)
}

func decodeID3Text(payload []byte) string {
	if len(payload) < 2 {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(decodeEncodedString(payload[0], payload[1:]), "\x00"))
}

func parseID3TXXX(payload []byte, out *parsedTags) {
	if len(payload) < 3 {
		return
	}
	enc := payload[0]
	desc, rest, ok := splitEncodedNull(enc, payload[1:])
	if !ok {
		return
	}
	if strings.EqualFold(strings.TrimSpace(desc), "REPLAYGAIN_TRACK_GAIN") {
		if g, ok := parseGainDB(decodeEncodedString(enc, rest)); ok {
			out.replayGainDB = g
		}
	}
}

func parseID3USLT(payload []byte) string {
	// USLT: [encoding(1)] [lang(3)] [content descriptor + null] [lyrics text]
	if len(payload) < 5 {
		return ""
	}
	enc := payload[0]
	_, body, ok := splitEncodedNull(enc, payload[4:])
	if !ok {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(decodeEncodedString(enc, body), "\x00"))
}

func parseID3APIC(payload []byte, out *parsedTags) {
	if len(payload) < 5 {
		return
	}
	enc := payload[0]
	mimeEnd := bytes.IndexByte(payload[1:], 0)
	if mimeEnd < 0 {
		return
	}
	mime := strings.ToLower(string(payload[1 : 1+mimeEnd]))
	rest := payload[1+mimeEnd+1:]
	if len(rest) < 2 {
		return
	}
	rest = rest[1:] // picture type
	_, imgBytes, ok := splitEncodedNull(enc, rest)
	if !ok || len(imgBytes) == 0 {
		return
	}
	out.coverData = append([]byte(nil), imgBytes...)
	if strings.Contains(mime, "png") {
		out.coverExt = ".png"
	} else {
		out.coverExt = ".jpg"
	}
}

func splitEncodedNull(enc byte, data []byte) (string, []byte, bool) {
	if enc == 1 || enc == 2 {
		for i := 0; i+1 < len(data); i += 2 {
			if data[i] == 0 && data[i+1] == 0 {
				return decodeEncodedString(enc, data[:i]), data[i+2:], true
			}
		}
		return "", nil, false
	}
	idx := bytes.IndexByte(data, 0)
	if idx < 0 {
		return "", nil, false
	}
	return decodeEncodedString(enc, data[:idx]), data[idx+1:], true
}

func decodeEncodedString(enc byte, raw []byte) string {
	switch enc {
	case 0: // ISO-8859-1
		runes := make([]rune, len(raw))
		for i, b := range raw {
			runes[i] = rune(b)
		}
		return string(runes)
	case 1, 2: // UTF-16 with BOM (1) or UTF-16BE (2)
		bo := binary.ByteOrder(binary.BigEndian)
		if enc == 1 && len(raw) >= 2 {
			if raw[0] == 0xFF && raw[1] == 0xFE {
				bo = binary.LittleEndian
				raw = raw[2:]
			} else if raw[0] == 0xFE && raw[1] == 0xFF {
				raw = raw[2:]
			}
		}
		n := len(raw) / 2
		u16 := make([]uint16, n)
		for i := range n {
			u16[i] = bo.Uint16(raw[i*2 : i*2+2])
		}
		return string(utf16.Decode(u16))
	default: // UTF-8
		return string(raw)
	}
}

func readMP4Tags(f *os.File, size int64, out *parsedTags) {
	if tr, err := mygomp4.ReadTrack(f, size); err == nil && tr != nil {
		out.codec = tr.Codec
		out.decodable = tr.Decodable()
		out.durationMS = tr.Duration.Milliseconds()
	}
	walkMP4Boxes(f, 0, size, 0, out)
}

func walkMP4Boxes(r io.ReaderAt, start, end int64, depth int, out *parsedTags) {
	if depth > 6 {
		return
	}
	var hdr [16]byte
	for pos := start; pos+8 <= end; {
		if _, err := r.ReadAt(hdr[:8], pos); err != nil {
			return
		}
		boxSize := int64(binary.BigEndian.Uint32(hdr[0:4]))
		boxType := string(hdr[4:8])
		headerLen := int64(8)
		if boxSize == 1 {
			if pos+16 > end {
				return
			}
			if _, err := r.ReadAt(hdr[8:16], pos+8); err != nil {
				return
			}
			boxSize = int64(binary.BigEndian.Uint64(hdr[8:16]))
			headerLen = 16
		} else if boxSize == 0 {
			boxSize = end - pos
		}
		if boxSize < headerLen || pos+boxSize > end {
			return
		}
		bodyStart := pos + headerLen
		bodyEnd := pos + boxSize
		switch boxType {
		case "moov", "udta", "ilst":
			walkMP4Boxes(r, bodyStart, bodyEnd, depth+1, out)
		case "meta":
			if bodyStart+4 < bodyEnd {
				walkMP4Boxes(r, bodyStart+4, bodyEnd, depth+1, out)
			}
		case "\xa9nam", "\xa9ART", "\xa9alb", "aART", "covr", "\xa9lyr":
			data, dataType, err := readMP4DataAtom(r, bodyStart, bodyEnd)
			if err == nil {
				switch boxType {
				case "\xa9nam":
					out.title = strings.TrimSpace(string(data))
				case "\xa9ART":
					out.artist = strings.TrimSpace(string(data))
				case "\xa9alb":
					out.album = strings.TrimSpace(string(data))
				case "aART":
					out.albumArtist = strings.TrimSpace(string(data))
				case "\xa9lyr":
					if out.lyrics == "" {
						out.lyrics = strings.TrimSpace(string(data))
					}
				case "covr":
					if len(out.coverData) == 0 {
						out.coverData = data
						if dataType == 14 {
							out.coverExt = ".png"
						} else {
							out.coverExt = ".jpg"
						}
					}
				}
			}
		}
		pos = bodyEnd
	}
}

func readMP4DataAtom(r io.ReaderAt, start, end int64) ([]byte, uint32, error) {
	var hdr [16]byte
	for pos := start; pos+16 <= end; {
		if _, err := r.ReadAt(hdr[:], pos); err != nil {
			return nil, 0, err
		}
		sz := int64(binary.BigEndian.Uint32(hdr[0:4]))
		if sz < 16 || pos+sz > end {
			return nil, 0, errors.New("invalid mp4 data atom")
		}
		if string(hdr[4:8]) == "data" {
			payloadLen := sz - 16
			if payloadLen <= 0 || payloadLen > 16*1024*1024 {
				return nil, 0, errors.New("mp4 data atom out of bounds")
			}
			buf := make([]byte, payloadLen)
			if _, err := r.ReadAt(buf, pos+16); err != nil {
				return nil, 0, err
			}
			dataType := binary.BigEndian.Uint32(hdr[8:12]) & 0x00FFFFFF
			return buf, dataType, nil
		}
		pos += sz
	}
	return nil, 0, errors.New("mp4 data atom not found")
}

func parseGainDB(raw string) (float64, bool) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimSuffix(strings.ToLower(cleaned), "db")
	cleaned = strings.TrimSpace(cleaned)
	v, err := strconv.ParseFloat(cleaned, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}
