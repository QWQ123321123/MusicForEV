package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"musicforev/internal/domain"
)

// LocalSourceID is the reserved source identifier for local filesystem fallback tracks.
const LocalSourceID = "local"

var supportedLocalExts = map[string]bool{
	".wav":  true,
	".mp3":  true,
	".flac": true,
	".ogg":  true,
	".m4a":  true,
	".mp4":  true,
	".aac":  true,
}

// IsLibraryFile limits watch notifications to scanner inputs.
func IsLibraryFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return supportedLocalExts[ext] || ext == ".jpg" || ext == ".jpeg" || ext == ".png"
}

// LocalProvider serves audio files scanned from user-authorized local folders.
type LocalProvider struct {
	aacSupported bool
}

// NewLocalProvider creates a LocalProvider aware of whether AAC-LC decoding is compiled in.
func NewLocalProvider(aacSupported bool) *LocalProvider {
	return &LocalProvider{aacSupported: aacSupported}
}

// ID returns "local".
func (p *LocalProvider) ID() string {
	return LocalSourceID
}

// OpenStream opens the underlying local file stored in track.ExtraJSON.
func (p *LocalProvider) OpenStream(ctx context.Context, track domain.Track) (*StreamHandle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var extra domain.LocalTrackExtra
	if err := json.Unmarshal([]byte(track.ExtraJSON), &extra); err != nil || strings.TrimSpace(extra.Path) == "" {
		return nil, errors.New("本地曲目缺少有效文件路径")
	}
	cleanPath := filepath.Clean(extra.Path)
	ext := strings.ToLower(filepath.Ext(cleanPath))
	if !supportedLocalExts[ext] {
		return nil, fmt.Errorf("不支持的音频格式 %s", ext)
	}
	if !p.aacSupported && (ext == ".aac" || extra.Codec == "mp4a") {
		return nil, errors.New("当前构建启用了 noaac 标签，不支持 AAC 解码")
	}
	if extra.Codec != "" && !extra.Decodable {
		return nil, fmt.Errorf("暂不支持该音频编码（%s，例如 HE-AAC / Opus）", extra.Codec)
	}
	f, err := os.Open(cleanPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开本地文件：%w", err)
	}
	var size int64 = -1
	if info, err := f.Stat(); err == nil {
		size = info.Size()
	}
	return &StreamHandle{
		Reader:        f,
		Closer:        f,
		BufferedRatio: func() float64 { return 1 },
		FormatHint:    strings.TrimPrefix(ext, "."),
		ContentSize:   size,
	}, nil
}

// ScanResult reports discovered local tracks and non-fatal counts for user notification.
type ScanResult struct {
	Tracks      []domain.Track
	SkippedUnok int
	Reused      map[domain.TrackKey]bool
}

// ScanFolders walks folders recursively, reads audio metadata and covers into coversDir, and returns deduplicated local tracks.
func (p *LocalProvider) ScanFolders(ctx context.Context, folders []string, coversDir string) (ScanResult, error) {
	return p.ScanIncremental(ctx, folders, coversDir, nil)
}

// ScanIncremental trusts only entries whose audio, artwork and decoder mode still match.
func (p *LocalProvider) ScanIncremental(ctx context.Context, folders []string, coversDir string, prior map[domain.TrackKey]domain.Track) (ScanResult, error) {
	res := ScanResult{Reused: make(map[domain.TrackKey]bool)}
	artwork := map[string]map[string]string{}
	valid := map[string]bool{}
	seen := map[domain.TrackKey]bool{}
	folderCoverCache := map[string]string{}
	now := time.Now()

	for _, rawFolder := range folders {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		root := filepath.Clean(strings.TrimSpace(rawFolder))
		if root == "" || root == "." {
			continue
		}
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			return res, fmt.Errorf("音乐文件夹不可用，已保留上次曲库：%s", root)
		}
		walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if !supportedLocalExts[ext] {
				return nil
			}
			cleanPath := filepath.Clean(path)
			sum := sha256.Sum256([]byte(strings.ToLower(cleanPath)))
			itemID := hex.EncodeToString(sum[:8])
			key, err := domain.FormatTrackKey(LocalSourceID, itemID)
			if err != nil || seen[key] {
				return nil
			}
			seen[key] = true

			fi, serr := d.Info()
			if serr != nil {
				return serr
			}
			fileSize := fi.Size()
			dir := filepath.Dir(cleanPath)
			images := artwork[dir]
			if images == nil {
				images, serr = artworkStamps(dir)
				if serr != nil {
					return serr
				}
				artwork[dir] = images
			}
			base := strings.ToLower(strings.TrimSuffix(d.Name(), filepath.Ext(d.Name())))
			stamp := fmt.Sprintf("v1:%t:%d:%d:%s:%s:%s:%s", p.aacSupported, fileSize, fi.ModTime().UnixNano(), images[base+".jpg"], images[base+".jpeg"], images[base+".png"], images[""])
			if old, ok := prior[key]; ok && old.Available && old.SourceID == LocalSourceID {
				var extra domain.LocalTrackExtra
				if json.Unmarshal([]byte(old.ExtraJSON), &extra) == nil && extra.Path == cleanPath && extra.Folder == root && extra.ScanStamp == stamp {
					ref := old.CoverRef
					if _, checked := valid[ref]; !checked && ref != "" && coversDir != "" && filepath.IsLocal(ref) && filepath.Base(ref) == ref {
						stat, e := os.Lstat(filepath.Join(coversDir, ref))
						valid[ref] = e == nil && stat.Mode().IsRegular() && stat.Size() > 0
					}
					if ref == "" || valid[ref] {
						res.Tracks = append(res.Tracks, old)
						res.Reused[key] = true
						if !extra.Decodable {
							res.SkippedUnok++
						}
						return nil
					}
				}
			}
			tags := readAudioTags(cleanPath, ext, fileSize)
			if !p.aacSupported && (ext == ".aac" || tags.codec == "mp4a") {
				tags.decodable = false
			}
			if !tags.decodable {
				res.SkippedUnok++
			}

			title := strings.TrimSpace(tags.title)
			if title == "" {
				title = strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
			}
			artist := strings.TrimSpace(tags.artist)
			if artist == "" {
				artist = "未知艺人"
			}
			album := strings.TrimSpace(tags.album)
			if album == "" {
				parent := filepath.Base(filepath.Dir(cleanPath))
				if parent != "" && parent != "." && parent != string(filepath.Separator) {
					album = parent
				}
			}

			coverRef := PersistCoverBytes(coversDir, tags.coverData, tags.coverExt)
			if coverRef == "" {
				// A mixed music folder can contain a different image for each song.
				base := strings.TrimSuffix(cleanPath, filepath.Ext(cleanPath))
				for _, suffix := range []string{".jpg", ".jpeg", ".png"} {
					if coverRef = cacheSidecar(coversDir, base+suffix); coverRef != "" {
						break
					}
				}
			}
			if coverRef == "" {
				dir := filepath.Dir(cleanPath)
				cached, checked := folderCoverCache[dir]
				if !checked {
					if fc := findFolderCover(dir); fc != "" {
						cached = cacheSidecar(coversDir, fc)
					}
					folderCoverCache[dir] = cached
				}
				coverRef = cached
			}

			extraBytes, _ := json.Marshal(domain.LocalTrackExtra{
				Path:      cleanPath,
				ScanStamp: stamp,
				Folder:    root,
				Codec:     tags.codec,
				Decodable: tags.decodable,
			})
			res.Tracks = append(res.Tracks, domain.Track{
				Key:          key,
				SourceID:     LocalSourceID,
				ItemID:       itemID,
				Title:        title,
				Artist:       artist,
				Album:        album,
				AlbumArtist:  tags.albumArtist,
				DurationMS:   tags.durationMS,
				CoverRef:     coverRef,
				ReplayGainDB: tags.replayGainDB,
				ExtraJSON:    string(extraBytes),
				Available:    true,
				UpdatedAt:    now,
			})
			return nil
		})
		if walkErr != nil && !errors.Is(walkErr, context.Canceled) {
			return res, walkErr
		}
	}
	return res, ctx.Err()
}

// Index images once per directory, avoiding three failed stat calls per song on warm scans.
func artworkStamps(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	images := map[string]string{}
	for _, e := range entries {
		name := strings.ToLower(e.Name())
		switch filepath.Ext(name) {
		case ".jpg", ".jpeg", ".png":
		default:
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		images[name] = fmt.Sprintf("%d-%d", info.Size(), info.ModTime().UnixNano())
		switch name {
		case "cover.jpg", "cover.jpeg", "cover.png", "folder.jpg", "folder.png", "front.jpg", "front.png":
			images[""] += name + images[name]
		}
	}
	return images, nil
}

func cacheSidecar(coversDir, path string) string {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 16<<20 {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (16<<20)+1))
	if err != nil {
		return ""
	}
	return PersistCoverBytes(coversDir, raw, strings.ToLower(filepath.Ext(path)))
}
