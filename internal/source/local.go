package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
}

// ScanFolders walks folders recursively, reads audio metadata and covers into coversDir, and returns deduplicated local tracks.
func (p *LocalProvider) ScanFolders(ctx context.Context, folders []string, coversDir string) (ScanResult, error) {
	var res ScanResult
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
			continue
		}
		walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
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

			var fileSize int64
			if fi, serr := d.Info(); serr == nil {
				fileSize = fi.Size()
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
				dir := filepath.Dir(cleanPath)
				cached, checked := folderCoverCache[dir]
				if !checked {
					if fc := findFolderCover(dir); fc != "" {
						if raw, rerr := os.ReadFile(fc); rerr == nil {
							cached = PersistCoverBytes(coversDir, raw, strings.ToLower(filepath.Ext(fc)))
						}
					}
					folderCoverCache[dir] = cached
				}
				coverRef = cached
			}

			extraBytes, _ := json.Marshal(domain.LocalTrackExtra{
				Path:      cleanPath,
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
