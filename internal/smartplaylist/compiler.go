package smartplaylist

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Spec combines a rule AST with allow-listed sort and limit parameters for SQL compilation.
type Spec struct {
	Rule       RuleGroup
	SortBy     string
	SortDir    string
	LimitCount int
}

// CompiledQuery contains strictly parameterized SELECT and COUNT SQL strings targeting tracks + track_user_meta.
type CompiledQuery struct {
	SelectSQL  string
	SelectArgs []any
	CountSQL   string
	CountArgs  []any
}

var textColumns = map[Field]string{
	FieldTitle:    "t.title",
	FieldArtist:   "t.artist",
	FieldAlbum:    "t.album",
	FieldSourceID: "t.source_id",
}

var numColumns = map[Field]string{
	FieldRating:     "m.rating",
	FieldPlayCount:  "m.play_count",
	FieldSkipCount:  "m.skip_count",
	FieldDurationMS: "t.duration_ms",
}

var dayColumns = map[Field]string{
	FieldAddedDaysAgo:      "m.added_at",
	FieldLastPlayedDaysAgo: "m.last_played_at",
}

var sortColumns = map[string]string{
	"added_at":       "COALESCE(m.added_at, 0)",
	"last_played_at": "COALESCE(m.last_played_at, 0)",
	"play_count":     "m.play_count",
	"rating":         "m.rating",
	"title":          "LOWER(t.title)",
	"artist":         "LOWER(t.artist)",
	"duration_ms":    "t.duration_ms",
}

var numericOps = map[Operator]string{
	OpEq:  "=",
	OpNeq: "!=",
	OpGT:  ">",
	OpGTE: ">=",
	OpLT:  "<",
	OpLTE: "<=",
}

// Compile validates spec and emits 100% parameterized SQL against available in-library tracks.
func Compile(spec Spec, now time.Time) (CompiledQuery, error) {
	if err := ValidateGroup(spec.Rule); err != nil {
		return CompiledQuery{}, err
	}
	sortKey := strings.TrimSpace(spec.SortBy)
	if sortKey == "" {
		sortKey = "added_at"
	}
	orderCol, ok := sortColumns[sortKey]
	if !ok {
		return CompiledQuery{}, fmt.Errorf("不允许的排序字段 %q", spec.SortBy)
	}
	dir := strings.ToLower(strings.TrimSpace(spec.SortDir))
	orderDir := "DESC"
	switch dir {
	case "", "desc":
		orderDir = "DESC"
	case "asc":
		orderDir = "ASC"
	default:
		return CompiledQuery{}, fmt.Errorf("不允许的排序方向 %q", spec.SortDir)
	}
	limit := spec.LimitCount
	if limit < 0 || limit > MaxLimitCount {
		return CompiledQuery{}, fmt.Errorf("条数上限必须在 0–%d 之间", MaxLimitCount)
	}

	var args []any
	pred, err := compileGroup(spec.Rule, now.Unix(), &args)
	if err != nil {
		return CompiledQuery{}, err
	}
	baseFrom := `FROM tracks t INNER JOIN track_user_meta m ON m.track_key = t.track_key WHERE m.in_library = 1 AND t.available = 1`
	if pred != "" {
		baseFrom += " AND (" + pred + ")"
	}
	countArgs := append([]any(nil), args...)
	selectArgs := append([]any(nil), args...)
	selectSQL := `SELECT
		t.track_key, t.source_id, t.item_id, t.title, t.artist, t.album, t.album_artist,
		t.duration_ms, t.cover_ref, t.replay_gain_db, t.extra_json, t.available, t.updated_at ` +
		baseFrom + ` ORDER BY ` + orderCol + ` ` + orderDir + `, LOWER(t.title) ASC`
	if limit > 0 {
		selectSQL += ` LIMIT ?`
		selectArgs = append(selectArgs, int64(limit))
	}
	return CompiledQuery{
		SelectSQL:  selectSQL,
		SelectArgs: selectArgs,
		CountSQL:   `SELECT COUNT(*) ` + baseFrom,
		CountArgs:  countArgs,
	}, nil
}

func compileGroup(g RuleGroup, nowUnix int64, args *[]any) (string, error) {
	parts := make([]string, 0, len(g.Conditions)+len(g.Groups))
	for _, c := range g.Conditions {
		expr, err := compileCondition(c, nowUnix, args)
		if err != nil {
			return "", err
		}
		parts = append(parts, "("+expr+")")
	}
	for _, sub := range g.Groups {
		expr, err := compileGroup(sub, nowUnix, args)
		if err != nil {
			return "", err
		}
		if expr != "" {
			parts = append(parts, "("+expr+")")
		}
	}
	if len(parts) == 0 {
		return "", nil
	}
	switch g.Logic {
	case LogicAll:
		return strings.Join(parts, " AND "), nil
	case LogicAny:
		return strings.Join(parts, " OR "), nil
	case LogicNone:
		return "NOT (" + strings.Join(parts, " OR ") + ")", nil
	default:
		return "", fmt.Errorf("不支持的逻辑运算符 %q", g.Logic)
	}
}

func compileCondition(c Condition, nowUnix int64, args *[]any) (string, error) {
	val := strings.TrimSpace(c.Value)
	if c.Field == FieldLiked {
		if c.Operator == OpIsTrue {
			return "m.liked = 1", nil
		}
		return "m.liked = 0", nil
	}
	if c.Field == FieldTag {
		switch c.Operator {
		case OpHasTag:
			*args = append(*args, strings.ToLower(val))
			return `EXISTS (SELECT 1 FROM track_tags tt INNER JOIN tags tg ON tg.id = tt.tag_id WHERE tt.track_key = t.track_key AND LOWER(tg.name) = ?)`, nil
		case OpNotHasTag:
			*args = append(*args, strings.ToLower(val))
			return `NOT EXISTS (SELECT 1 FROM track_tags tt INNER JOIN tags tg ON tg.id = tt.tag_id WHERE tt.track_key = t.track_key AND LOWER(tg.name) = ?)`, nil
		case OpHasAnyTag:
			return `EXISTS (SELECT 1 FROM track_tags tt WHERE tt.track_key = t.track_key)`, nil
		case OpHasNoTag:
			return `NOT EXISTS (SELECT 1 FROM track_tags tt WHERE tt.track_key = t.track_key)`, nil
		}
	}
	if col, ok := textColumns[c.Field]; ok {
		switch c.Operator {
		case OpEq:
			*args = append(*args, strings.ToLower(val))
			return "LOWER(" + col + ") = ?", nil
		case OpNeq:
			*args = append(*args, strings.ToLower(val))
			return "LOWER(" + col + ") != ?", nil
		case OpContains:
			*args = append(*args, "%"+escapeLike(strings.ToLower(val))+"%")
			return `LOWER(` + col + `) LIKE ? ESCAPE '\'`, nil
		case OpNotContains:
			*args = append(*args, "%"+escapeLike(strings.ToLower(val))+"%")
			return `LOWER(` + col + `) NOT LIKE ? ESCAPE '\'`, nil
		case OpStartsWith:
			*args = append(*args, escapeLike(strings.ToLower(val))+"%")
			return `LOWER(` + col + `) LIKE ? ESCAPE '\'`, nil
		}
	}
	if col, ok := numColumns[c.Field]; ok {
		n, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			return "", err
		}
		if c.Field == FieldDurationMS {
			// UI collects duration in whole seconds for readability; convert to stored milliseconds.
			n *= 1000
		}
		sqlOp := numericOps[c.Operator]
		*args = append(*args, n)
		return col + " " + sqlOp + " ?", nil
	}
	if col, ok := dayColumns[c.Field]; ok {
		days, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			return "", err
		}
		const secPerDay int64 = 86400
		cutoff := nowUnix - days*secPerDay
		switch c.Operator {
		case OpLTE:
			*args = append(*args, cutoff)
			return col + " IS NOT NULL AND " + col + " >= ?", nil
		case OpLT:
			*args = append(*args, cutoff)
			return col + " IS NOT NULL AND " + col + " > ?", nil
		case OpGTE:
			// Never-played tracks match "last_played_days_ago >= N" so forgotten favorites surface cleanly.
			*args = append(*args, cutoff)
			return "(" + col + " IS NULL OR " + col + " <= ?)", nil
		case OpGT:
			*args = append(*args, cutoff)
			return "(" + col + " IS NULL OR " + col + " < ?)", nil
		case OpEq:
			start := nowUnix - (days+1)*secPerDay
			*args = append(*args, start, cutoff)
			return col + " IS NOT NULL AND " + col + " > ? AND " + col + " <= ?", nil
		}
	}
	return "", fmt.Errorf("无法编译条件 %s %s", c.Field, c.Operator)
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
