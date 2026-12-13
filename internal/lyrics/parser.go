package lyrics

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"musicforev/internal/domain"
	"musicforev/internal/source"
)

const translationMergeToleranceMS = 350

var (
	lineTagRe   = regexp.MustCompile(`^\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]`)
	offsetTagRe = regexp.MustCompile(`(?i)^\[offset:\s*([+-]?\d+)\s*\]$`)
	metaTagRe   = regexp.MustCompile(`(?i)^\[(ti|ar|al|au|by|re|ve|length):.*\]$`)
	wordTagRe   = regexp.MustCompile(`<(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?>`)
)

// Some providers put credits in a JSON line rather than an LRC tag. Only
// unwrap the complete t/c/tx shape; braces alone are valid lyric text.
func creditText(text string) string {
	line := strings.TrimSpace(text)
	if !strings.HasPrefix(line, "{") || !strings.HasSuffix(line, "}") {
		return text
	}
	var credit struct {
		Time  *int64 `json:"t"`
		Parts []struct {
			Text *string `json:"tx"`
		} `json:"c"`
	}
	if err := json.Unmarshal([]byte(line), &credit); err != nil || credit.Time == nil {
		return text
	}
	var b strings.Builder
	for _, part := range credit.Parts {
		if part.Text == nil {
			return text
		}
		b.WriteString(*part.Text)
	}
	if display := strings.TrimSpace(b.String()); display != "" {
		return display
	}
	return text
}

// Normalize after translation merging, including on reads of pre-fix caches.
func normalizeCredits(lines []domain.LyricLine) {
	for i := range lines {
		ln := &lines[i]
		if text := creditText(ln.Text); text != ln.Text {
			ln.Text = text
			// Karaoke renderers otherwise redraw the original serialized words.
			ln.Words = nil
		}
		ln.Translation = creditText(ln.Translation)
	}
}

func isGarbageLyricText(s string) bool {
	trimmed := strings.TrimSpace(s)
	switch strings.ToLower(trimmed) {
	case "", "[object object]", "[object undefined]", "[object null]":
		return true
	default:
		return false
	}
}

func isValidLyricDoc(doc *domain.LyricDocument) bool {
	if doc == nil || len(doc.Lines) == 0 {
		return false
	}
	for _, ln := range doc.Lines {
		if !isGarbageLyricText(ln.Text) {
			return true
		}
	}
	return false
}

// Parse normalizes structured lyric arrays, enhanced word-timed LRC (<mm:ss.xx>), standard LRC,
// optional translation LRC, or plain text into a sorted LyricDocument.
func Parse(payload source.LyricPayload, trackKey domain.TrackKey) *domain.LyricDocument {
	if len(payload.Lines) > 0 {
		lines := make([]domain.LyricLine, 0, len(payload.Lines))
		for _, ln := range payload.Lines {
			cp := ln.Clone()
			cp.Text = strings.TrimSpace(cp.Text)
			cp.Translation = strings.TrimSpace(cp.Translation)
			if cp.Text == "" && len(cp.Words) > 0 {
				var b strings.Builder
				for _, w := range cp.Words {
					b.WriteString(w.Text)
				}
				cp.Text = strings.TrimSpace(b.String())
			}
			if isGarbageLyricText(cp.Text) {
				continue
			}
			if cp.StartMS < 0 {
				cp.StartMS = 0
			}
			if len(cp.Words) > 0 {
				sort.SliceStable(cp.Words, func(i, j int) bool {
					return cp.Words[i].StartMS < cp.Words[j].StartMS
				})
				fillWordEndTimes(cp.Words, cp.EndMS)
			}
			lines = append(lines, cp)
		}
		if len(lines) == 0 {
			return nil
		}
		sort.SliceStable(lines, func(i, j int) bool {
			return lines[i].StartMS < lines[j].StartMS
		})
		fillLineEndTimes(lines)
		if strings.TrimSpace(payload.TranslationLRC) != "" {
			if trans, _ := parseLRCLines(payload.TranslationLRC); len(trans) > 0 {
				mergeTranslations(lines, trans)
			}
		}
		normalizeCredits(lines)
		format := payload.Format
		if format == "" {
			if slices.ContainsFunc(lines, func(line domain.LyricLine) bool { return len(line.Words) > 0 }) {
				format = domain.LyricFormatWords
			} else {
				format = domain.LyricFormatLRC
			}
		}
		return &domain.LyricDocument{
			TrackKey:   trackKey,
			SourceID:   payload.SourceID,
			SourceName: payload.SourceName,
			Title:      payload.Title,
			Artist:     payload.Artist,
			Format:     format,
			Lines:      lines,
		}
	}

	raw := strings.TrimPrefix(payload.RawLRC, "\uFEFF")
	if isGarbageLyricText(raw) {
		return nil
	}
	lines, enhanced := parseLRCLines(raw)
	format := domain.LyricFormatLRC
	if enhanced {
		format = domain.LyricFormatEnhanced
	}
	if len(lines) == 0 {
		plain := parsePlainLines(raw)
		if len(plain) == 0 {
			return nil
		}
		lines = plain
		format = domain.LyricFormatPlain
	} else {
		sort.SliceStable(lines, func(i, j int) bool {
			return lines[i].StartMS < lines[j].StartMS
		})
		fillLineEndTimes(lines)
		for i := range lines {
			if len(lines[i].Words) > 0 {
				fillWordEndTimes(lines[i].Words, lines[i].EndMS)
			}
		}
		if strings.TrimSpace(payload.TranslationLRC) != "" {
			if trans, _ := parseLRCLines(strings.TrimPrefix(payload.TranslationLRC, "\uFEFF")); len(trans) > 0 {
				mergeTranslations(lines, trans)
			}
		}
	}
	normalizeCredits(lines)
	return &domain.LyricDocument{
		TrackKey:   trackKey,
		SourceID:   payload.SourceID,
		SourceName: payload.SourceName,
		Title:      payload.Title,
		Artist:     payload.Artist,
		Format:     format,
		Lines:      lines,
	}
}

func parseLRCLines(raw string) ([]domain.LyricLine, bool) {
	rawLines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var offsetMS int64
	var out []domain.LyricLine
	enhancedAny := false

	for _, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if m := offsetTagRe.FindStringSubmatch(trimmed); len(m) == 2 {
			if v, err := strconv.ParseInt(m[1], 10, 64); err == nil {
				offsetMS = v
			}
			continue
		}
		if metaTagRe.MatchString(trimmed) {
			continue
		}
		var stamps []int64
		rest := trimmed
		for {
			m := lineTagRe.FindStringSubmatchIndex(rest)
			if m == nil {
				break
			}
			ts := parseTimestampMS(rest[m[2]:m[3]], rest[m[4]:m[5]], submatchOrEmpty(rest, m[6], m[7]))
			stamps = append(stamps, ts)
			rest = strings.TrimLeft(rest[m[1]:], " ")
		}
		if len(stamps) == 0 {
			continue
		}
		body := strings.TrimSpace(rest)
		if body == "" {
			continue
		}
		for _, base := range stamps {
			shiftedBase := max(base-offsetMS, 0)
			if words, plain, ok := parseEnhancedWords(body, shiftedBase, offsetMS); ok {
				enhancedAny = true
				out = append(out, domain.LyricLine{
					StartMS: shiftedBase,
					Text:    plain,
					Words:   words,
				})
				continue
			}
			out = append(out, domain.LyricLine{
				StartMS: shiftedBase,
				Text:    body,
			})
		}
	}
	return out, enhancedAny
}

func parseEnhancedWords(body string, lineStartMS, offsetMS int64) ([]domain.LyricWord, string, bool) {
	locs := wordTagRe.FindAllStringSubmatchIndex(body, -1)
	if len(locs) == 0 {
		return nil, "", false
	}
	words := make([]domain.LyricWord, 0, len(locs)+1)
	var plain strings.Builder
	if locs[0][0] > 0 {
		prefix := body[:locs[0][0]]
		if prefix != "" {
			words = append(words, domain.LyricWord{StartMS: lineStartMS, Text: prefix})
			plain.WriteString(prefix)
		}
	}
	for i, loc := range locs {
		ts := parseTimestampMS(body[loc[2]:loc[3]], body[loc[4]:loc[5]], submatchOrEmpty(body, loc[6], loc[7]))
		ts = max(ts-offsetMS, 0)
		textStart := loc[1]
		textEnd := len(body)
		if i+1 < len(locs) {
			textEnd = locs[i+1][0]
		}
		seg := body[textStart:textEnd]
		if seg == "" {
			// Trailing end-of-line timestamp closes the preceding word.
			if len(words) > 0 && ts > words[len(words)-1].StartMS {
				words[len(words)-1].EndMS = ts
			}
			continue
		}
		words = append(words, domain.LyricWord{StartMS: ts, Text: seg})
		plain.WriteString(seg)
	}
	text := strings.TrimSpace(plain.String())
	if text == "" || len(words) == 0 {
		return nil, "", false
	}
	return words, text, true
}

func parsePlainLines(raw string) []domain.LyricLine {
	parts := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	out := make([]domain.LyricLine, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" || metaTagRe.MatchString(t) || offsetTagRe.MatchString(t) {
			continue
		}
		out = append(out, domain.LyricLine{Text: t})
	}
	return out
}

func mergeTranslations(primary, trans []domain.LyricLine) {
	sort.SliceStable(trans, func(i, j int) bool {
		return trans[i].StartMS < trans[j].StartMS
	})
	for i := range primary {
		bestIdx := -1
		bestDiff := int64(math.MaxInt64)
		for j, tl := range trans {
			diff := primary[i].StartMS - tl.StartMS
			if diff < 0 {
				diff = -diff
			}
			if diff <= translationMergeToleranceMS && diff < bestDiff {
				bestDiff = diff
				bestIdx = j
			}
		}
		if bestIdx >= 0 && trans[bestIdx].Text != primary[i].Text {
			primary[i].Translation = trans[bestIdx].Text
		}
	}
}

func fillLineEndTimes(lines []domain.LyricLine) {
	for i := range lines {
		if lines[i].EndMS > lines[i].StartMS {
			continue
		}
		if i+1 < len(lines) && lines[i+1].StartMS > lines[i].StartMS {
			lines[i].EndMS = lines[i+1].StartMS
		}
	}
}

func fillWordEndTimes(words []domain.LyricWord, lineEndMS int64) {
	for i := range words {
		if words[i].EndMS > words[i].StartMS {
			continue
		}
		if i+1 < len(words) && words[i+1].StartMS > words[i].StartMS {
			words[i].EndMS = words[i+1].StartMS
		} else if lineEndMS > words[i].StartMS {
			words[i].EndMS = lineEndMS
		}
	}
}

func parseTimestampMS(minStr, secStr, fracStr string) int64 {
	mins, _ := strconv.ParseInt(minStr, 10, 64)
	secs, _ := strconv.ParseInt(secStr, 10, 64)
	var ms int64
	switch len(fracStr) {
	case 1:
		v, _ := strconv.ParseInt(fracStr, 10, 64)
		ms = v * 100
	case 2:
		v, _ := strconv.ParseInt(fracStr, 10, 64)
		ms = v * 10
	case 3:
		v, _ := strconv.ParseInt(fracStr, 10, 64)
		ms = v
	}
	return mins*60_000 + secs*1000 + ms
}

func submatchOrEmpty(s string, start, end int) string {
	if start < 0 || end < 0 || end > len(s) {
		return ""
	}
	return s[start:end]
}
