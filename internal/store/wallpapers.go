package store

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"musicforev/internal/domain"
)

const (
	kvKeyWallpapers = "wallpapers"
	thumbWidth      = 320
	thumbHeight     = 180
)

var (
	// ErrUnsupportedWallpaper is returned when the chosen file extension is not in the allow-list.
	ErrUnsupportedWallpaper = errors.New("不支持的壁纸格式")
	// ErrWallpaperTooLarge is returned when an imported file exceeds the size cap for its kind.
	ErrWallpaperTooLarge = errors.New("壁纸文件体积超出限制")
	// ErrInvalidWallpaperID is returned when a wallpaper filename fails containment validation.
	ErrInvalidWallpaperID = errors.New("非法的壁纸标识")
)

var allowedWallpaperExts = map[string]bool{
	".png":  false,
	".apng": false,
	".jpg":  false,
	".jpeg": false,
	".webp": false,
	".bmp":  false,
	".gif":  false,
	".mp4":  true,
	".m4v":  true,
	".mov":  true,
	".webm": true,
	".mkv":  true,
}

// ResolveWallpaperFile validates id as a single safe filename confined strictly inside rootDir.
func ResolveWallpaperFile(rootDir, id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`) || filepath.Base(id) != id {
		return "", ErrInvalidWallpaperID
	}
	cleanRoot := filepath.Clean(rootDir)
	if cleanRoot == "" || cleanRoot == "." {
		return "", ErrInvalidWallpaperID
	}
	candidate := filepath.Clean(filepath.Join(cleanRoot, id))
	rel, err := filepath.Rel(cleanRoot, candidate)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", ErrInvalidWallpaperID
	}
	// Resolve existing symlinks so links placed inside the directory cannot escape it.
	if realRoot, err := filepath.EvalSymlinks(cleanRoot); err == nil {
		if realCandidate, err := filepath.EvalSymlinks(candidate); err == nil {
			realRel, relErr := filepath.Rel(realRoot, realCandidate)
			if relErr != nil || realRel == "." || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) || filepath.IsAbs(realRel) {
				return "", ErrInvalidWallpaperID
			}
		}
	}
	return candidate, nil
}

// ListWallpapers returns persisted wallpaper entries whose files still exist inside paths.WallpapersDir.
func (s *Store) ListWallpapers(ctx context.Context, paths Paths) ([]domain.WallpaperItem, error) {
	raw, found, err := s.getKV(ctx, kvKeyWallpapers)
	if err != nil || !found {
		return nil, err
	}
	var items []domain.WallpaperItem
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, nil
	}
	live := make([]domain.WallpaperItem, 0, len(items))
	changed := false
	for _, it := range items {
		fullPath, err := ResolveWallpaperFile(paths.WallpapersDir, it.ID)
		if err != nil {
			changed = true
			continue
		}
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() {
			changed = true
			continue
		}
		if it.ThumbFile != "" {
			if thumbPath, err := ResolveWallpaperFile(paths.WallpaperThumbsDir, it.ThumbFile); err != nil {
				it.ThumbFile = ""
				changed = true
			} else if tinfo, err := os.Stat(thumbPath); err != nil || tinfo.IsDir() {
				it.ThumbFile = ""
				changed = true
			}
		}
		live = append(live, it)
	}
	if changed {
		_ = s.saveWallpapers(ctx, live)
	}
	return live, nil
}

// WallpaperImageConfig bounds decoded pixels, not just compressed file size.
// Check both new imports (before thumbnail generation) and older profiles.
func WallpaperImageConfig(r io.Reader) (image.Config, string, error) {
	cfg, format, err := image.DecodeConfig(r)
	if err != nil {
		return image.Config{}, "", fmt.Errorf("读取壁纸尺寸失败: %w", err)
	}
	if cfg.Height <= 0 || cfg.Width <= 0 || cfg.Width > 64_000_000/cfg.Height {
		return image.Config{}, "", errors.New("壁纸超过 6400 万像素或尺寸无效")
	}
	return cfg, format, nil
}

// ImportWallpaper validates and copies srcPath into paths.WallpapersDir with SHA-256 deduplication.
func (s *Store) ImportWallpaper(ctx context.Context, paths Paths, srcPath string) (domain.WallpaperItem, []domain.WallpaperItem, error) {
	if err := ctx.Err(); err != nil {
		return domain.WallpaperItem{}, nil, err
	}
	cleanedSrc := filepath.Clean(strings.TrimSpace(srcPath))
	ext := strings.ToLower(filepath.Ext(cleanedSrc))
	isVideo, ok := allowedWallpaperExts[ext]
	if !ok {
		return domain.WallpaperItem{}, nil, fmt.Errorf("%w: %s", ErrUnsupportedWallpaper, ext)
	}
	info, err := os.Stat(cleanedSrc)
	if err != nil {
		return domain.WallpaperItem{}, nil, fmt.Errorf("读取壁纸文件失败: %w", err)
	}
	if !info.Mode().IsRegular() {
		return domain.WallpaperItem{}, nil, errors.New("请选择有效的本地文件")
	}
	maxBytes := domain.MaxWallpaperImageBytes
	if isVideo {
		maxBytes = domain.MaxWallpaperVideoBytes
	}
	if info.Size() == 0 {
		return domain.WallpaperItem{}, nil, errors.New("所选壁纸文件为空")
	}
	if info.Size() > maxBytes {
		return domain.WallpaperItem{}, nil, fmt.Errorf("%w（上限 %d MB）", ErrWallpaperTooLarge, maxBytes/(1024*1024))
	}
	if err := paths.EnsureDirs(); err != nil {
		return domain.WallpaperItem{}, nil, err
	}

	src, err := os.Open(cleanedSrc)
	if err != nil {
		return domain.WallpaperItem{}, nil, fmt.Errorf("打开壁纸文件失败: %w", err)
	}
	defer src.Close()

	tmp, err := os.CreateTemp(paths.WallpapersDir, ".import-*.tmp")
	if err != nil {
		return domain.WallpaperItem{}, nil, fmt.Errorf("创建临时壁纸文件失败: %w", err)
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(src, maxBytes+1))
	if err == nil && !isVideo && written <= maxBytes {
		if _, err = tmp.Seek(0, io.SeekStart); err == nil {
			_, _, err = WallpaperImageConfig(tmp)
		}
	}
	if closeErr := tmp.Close(); err == nil && closeErr != nil {
		err = closeErr
	}
	if err != nil {
		return domain.WallpaperItem{}, nil, fmt.Errorf("复制壁纸文件失败: %w", err)
	}
	if written > maxBytes {
		return domain.WallpaperItem{}, nil, fmt.Errorf("%w（上限 %d MB）", ErrWallpaperTooLarge, maxBytes/(1024*1024))
	}

	stem := hex.EncodeToString(hasher.Sum(nil)[:8])
	id := stem + ext
	dstPath, err := ResolveWallpaperFile(paths.WallpapersDir, id)
	if err != nil {
		return domain.WallpaperItem{}, nil, err
	}
	if _, statErr := os.Stat(dstPath); errors.Is(statErr, os.ErrNotExist) {
		if err := os.Rename(tmpPath, dstPath); err != nil {
			return domain.WallpaperItem{}, nil, fmt.Errorf("保存壁纸文件失败: %w", err)
		}
		cleanupTmp = false
	}

	kind := detectWallpaperKind(ext, isVideo, dstPath)
	var thumbFile string
	if kind != domain.WallpaperKindVideo {
		candidateThumb := stem + ".jpg"
		if thumbPath, err := ResolveWallpaperFile(paths.WallpaperThumbsDir, candidateThumb); err == nil {
			if _, err := os.Stat(thumbPath); err == nil {
				thumbFile = candidateThumb
			} else if err := writeWallpaperThumb(dstPath, thumbPath); err == nil {
				thumbFile = candidateThumb
			}
		}
	}

	baseName := strings.TrimSuffix(filepath.Base(cleanedSrc), filepath.Ext(cleanedSrc))
	if strings.TrimSpace(baseName) == "" {
		baseName = stem
	}
	item := domain.WallpaperItem{
		ID:        id,
		Name:      baseName,
		Kind:      kind,
		Ext:       strings.TrimPrefix(ext, "."),
		SizeBytes: written,
		AddedAt:   time.Now().Unix(),
		ThumbFile: thumbFile,
	}

	existing, err := s.ListWallpapers(ctx, paths)
	if err != nil {
		return domain.WallpaperItem{}, nil, err
	}
	updated := make([]domain.WallpaperItem, 0, len(existing)+1)
	updated = append(updated, item)
	for _, cur := range existing {
		if cur.ID != item.ID {
			updated = append(updated, cur)
		}
	}
	if err := s.saveWallpapers(ctx, updated); err != nil {
		return domain.WallpaperItem{}, nil, err
	}
	return item, updated, nil
}

// DeleteWallpaper removes the managed wallpaper file, its thumbnail, and its history entry.
// Callers must close any open VideoPlayer backed by id before invoking DeleteWallpaper on Windows.
func (s *Store) DeleteWallpaper(ctx context.Context, paths Paths, id string) ([]domain.WallpaperItem, error) {
	fullPath, err := ResolveWallpaperFile(paths.WallpapersDir, id)
	if err != nil {
		return nil, err
	}
	items, err := s.ListWallpapers(ctx, paths)
	if err != nil {
		return nil, err
	}
	var thumbFile string
	kept := make([]domain.WallpaperItem, 0, len(items))
	for _, it := range items {
		if it.ID == id {
			thumbFile = it.ThumbFile
			continue
		}
		kept = append(kept, it)
	}
	if err := os.Remove(fullPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("删除壁纸文件失败: %w", err)
	}
	if thumbFile != "" {
		if thumbPath, err := ResolveWallpaperFile(paths.WallpaperThumbsDir, thumbFile); err == nil {
			_ = os.Remove(thumbPath)
		}
	}
	if err := s.saveWallpapers(ctx, kept); err != nil {
		return nil, err
	}
	return kept, nil
}

func (s *Store) saveWallpapers(ctx context.Context, items []domain.WallpaperItem) error {
	if items == nil {
		items = []domain.WallpaperItem{}
	}
	payload, err := json.Marshal(items)
	if err != nil {
		return fmt.Errorf("store: marshal wallpapers: %w", err)
	}
	return s.setKV(ctx, kvKeyWallpapers, string(payload))
}

func detectWallpaperKind(ext string, isVideo bool, filePath string) domain.WallpaperKind {
	if isVideo {
		return domain.WallpaperKindVideo
	}
	switch ext {
	case ".png", ".apng":
		if isAnimatedPNG(filePath) {
			return domain.WallpaperKindAnimated
		}
	case ".gif":
		if isAnimatedGIF(filePath) {
			return domain.WallpaperKindAnimated
		}
	}
	return domain.WallpaperKindImage
}

// isAnimatedPNG inspects PNG chunk headers prior to IDAT for an acTL box with num_frames > 1.
func isAnimatedPNG(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	var sig [8]byte
	pngSig := [8]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if _, err := io.ReadFull(f, sig[:]); err != nil || sig != pngSig {
		return false
	}
	var hdr [8]byte
	for {
		if _, err := io.ReadFull(f, hdr[:]); err != nil {
			return false
		}
		length := binary.BigEndian.Uint32(hdr[0:4])
		chunkType := string(hdr[4:8])
		if chunkType == "acTL" && length == 8 {
			var body [8]byte
			if _, err := io.ReadFull(f, body[:]); err != nil {
				return false
			}
			return binary.BigEndian.Uint32(body[0:4]) > 1
		}
		if chunkType == "IDAT" || chunkType == "IEND" {
			return false
		}
		if _, err := f.Seek(int64(length)+4, io.SeekCurrent); err != nil {
			return false
		}
	}
}

// isAnimatedGIF scans block delimiters and returns true as soon as a second image frame is encountered.
func isAnimatedGIF(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	r := bufio.NewReader(f)
	var header [13]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return false
	}
	prefix := string(header[:6])
	if prefix != "GIF87a" && prefix != "GIF89a" {
		return false
	}
	packed := header[10]
	if packed&0x80 != 0 {
		gctSize := 3 * (1 << ((packed & 0x07) + 1))
		if _, err := io.CopyN(io.Discard, r, int64(gctSize)); err != nil {
			return false
		}
	}
	frames := 0
	for {
		b, err := r.ReadByte()
		if err != nil || b == 0x3B {
			return false
		}
		switch b {
		case 0x2C: // Image Descriptor
			frames++
			if frames >= 2 {
				return true
			}
			var desc [9]byte
			if _, err := io.ReadFull(r, desc[:]); err != nil {
				return false
			}
			if desc[8]&0x80 != 0 {
				lctSize := 3 * (1 << ((desc[8] & 0x07) + 1))
				if _, err := io.CopyN(io.Discard, r, int64(lctSize)); err != nil {
					return false
				}
			}
			if _, err := r.ReadByte(); err != nil { // LZW minimum code size
				return false
			}
			if !skipGIFSubBlocks(r) {
				return false
			}
		case 0x21: // Extension block
			if _, err := r.ReadByte(); err != nil {
				return false
			}
			if !skipGIFSubBlocks(r) {
				return false
			}
		default:
			return false
		}
	}
}

func skipGIFSubBlocks(r *bufio.Reader) bool {
	for {
		n, err := r.ReadByte()
		if err != nil {
			return false
		}
		if n == 0 {
			return true
		}
		if _, err := io.CopyN(io.Discard, r, int64(n)); err != nil {
			return false
		}
	}
}

func writeWallpaperThumb(srcPath, dstPath string) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()

	src, _, err := image.Decode(f)
	if err != nil {
		return err
	}
	sb := src.Bounds()
	if sb.Dx() <= 0 || sb.Dy() <= 0 {
		return errors.New("empty image bounds")
	}

	// Center-crop to match the 16:9 thumbnail preview aspect ratio.
	crop := sb
	if sb.Dx()*thumbHeight > sb.Dy()*thumbWidth {
		targetW := max(1, sb.Dy()*thumbWidth/thumbHeight)
		dx := (sb.Dx() - targetW) / 2
		crop = image.Rect(sb.Min.X+dx, sb.Min.Y, sb.Min.X+dx+targetW, sb.Max.Y)
	} else {
		targetH := max(1, sb.Dx()*thumbHeight/thumbWidth)
		dy := (sb.Dy() - targetH) / 2
		crop = image.Rect(sb.Min.X, sb.Min.Y+dy, sb.Max.X, sb.Min.Y+dy+targetH)
	}

	dst := image.NewRGBA(image.Rect(0, 0, thumbWidth, thumbHeight))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, xdraw.Over, nil)

	tmp, err := os.CreateTemp(filepath.Dir(dstPath), ".thumb-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := jpeg.Encode(tmp, dst, &jpeg.Options{Quality: 84}); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// WallpaperDialogExtensions returns the allow-listed file extensions grouped for the native open dialog.
func WallpaperDialogExtensions() (all, images, animated, videos []string) {
	images = []string{"png", "jpg", "jpeg", "webp", "bmp"}
	animated = []string{"gif", "apng"}
	videos = []string{"mp4", "m4v", "mov", "webm", "mkv"}
	all = slices.Concat(images, animated, videos)
	return all, images, animated, videos
}
