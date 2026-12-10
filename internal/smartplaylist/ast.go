package smartplaylist

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"musicforev/internal/domain"
)

const (
	// RuleSchemaVersion versions serialized RuleGroup JSON persisted in smart_playlists.rule_json.
	RuleSchemaVersion = 1
	// MaxGroupDepth limits recursive nesting to protect both UI layout and SQLite query expression depth.
	MaxGroupDepth = 6
	// MaxConditionCount caps total leaf conditions per smart playlist.
	MaxConditionCount = 64
	// MaxLimitCount bounds SQL LIMIT clauses produced by the compiler.
	MaxLimitCount = 1000
)

// LogicOp combines child conditions/groups inside a RuleGroup.
type LogicOp string

const (
	LogicAll  LogicOp = "all"
	LogicAny  LogicOp = "any"
	LogicNone LogicOp = "none"
)

// Field names an explicitly allow-listed filterable column or relation.
type Field string

const (
	FieldTag               Field = "tag"
	FieldLiked             Field = "liked"
	FieldRating            Field = "rating"
	FieldTitle             Field = "title"
	FieldArtist            Field = "artist"
	FieldAlbum             Field = "album"
	FieldSourceID          Field = "source_id"
	FieldPlayCount         Field = "play_count"
	FieldSkipCount         Field = "skip_count"
	FieldDurationMS        Field = "duration_ms"
	FieldAddedDaysAgo      Field = "added_days_ago"
	FieldLastPlayedDaysAgo Field = "last_played_days_ago"
)

// Operator names an explicitly allow-listed comparison operator.
type Operator string

const (
	OpEq          Operator = "eq"
	OpNeq         Operator = "neq"
	OpContains    Operator = "contains"
	OpNotContains Operator = "not_contains"
	OpStartsWith  Operator = "starts_with"
	OpGT          Operator = "gt"
	OpGTE         Operator = "gte"
	OpLT          Operator = "lt"
	OpLTE         Operator = "lte"
	OpIsTrue      Operator = "is_true"
	OpIsFalse     Operator = "is_false"
	OpHasTag      Operator = "has_tag"
	OpNotHasTag   Operator = "not_has_tag"
	OpHasAnyTag   Operator = "has_any_tag"
	OpHasNoTag    Operator = "has_no_tag"
)

// FieldKind classifies value syntax and legal operators for a Field.
type FieldKind string

const (
	KindText   FieldKind = "text"
	KindNumber FieldKind = "number"
	KindBool   FieldKind = "bool"
	KindTag    FieldKind = "tag"
)

// FieldSpec supplies UI labels and allow-listed operators for each Field.
type FieldSpec struct {
	Field     Field
	Label     string
	Kind      FieldKind
	Operators []Operator
}

// AllFields lists every valid smart playlist field in UI presentation order.
var AllFields = []FieldSpec{
	{Field: FieldTag, Label: "标签", Kind: KindTag, Operators: []Operator{OpHasTag, OpNotHasTag, OpHasAnyTag, OpHasNoTag}},
	{Field: FieldLiked, Label: "红心收藏", Kind: KindBool, Operators: []Operator{OpIsTrue, OpIsFalse}},
	{Field: FieldRating, Label: "评分 (0–5)", Kind: KindNumber, Operators: []Operator{OpGTE, OpLTE, OpEq, OpNeq, OpGT, OpLT}},
	{Field: FieldTitle, Label: "曲名", Kind: KindText, Operators: []Operator{OpContains, OpNotContains, OpEq, OpNeq, OpStartsWith}},
	{Field: FieldArtist, Label: "艺人", Kind: KindText, Operators: []Operator{OpContains, OpNotContains, OpEq, OpNeq, OpStartsWith}},
	{Field: FieldAlbum, Label: "专辑", Kind: KindText, Operators: []Operator{OpContains, OpNotContains, OpEq, OpNeq, OpStartsWith}},
	{Field: FieldSourceID, Label: "音源 ID", Kind: KindText, Operators: []Operator{OpEq, OpNeq, OpContains}},
	{Field: FieldPlayCount, Label: "播放次数", Kind: KindNumber, Operators: []Operator{OpGTE, OpLTE, OpEq, OpGT, OpLT}},
	{Field: FieldSkipCount, Label: "跳过次数", Kind: KindNumber, Operators: []Operator{OpGTE, OpLTE, OpEq, OpGT, OpLT}},
	{Field: FieldDurationMS, Label: "时长 (秒)", Kind: KindNumber, Operators: []Operator{OpGTE, OpLTE, OpGT, OpLT}},
	{Field: FieldAddedDaysAgo, Label: "入库距今天数", Kind: KindNumber, Operators: []Operator{OpLTE, OpGTE, OpLT, OpGT, OpEq}},
	{Field: FieldLastPlayedDaysAgo, Label: "上次播放距今天数", Kind: KindNumber, Operators: []Operator{OpLTE, OpGTE, OpLT, OpGT, OpEq}},
}

// OperatorLabel returns a concise Chinese display caption for op.
func OperatorLabel(op Operator) string {
	switch op {
	case OpEq:
		return "等于"
	case OpNeq:
		return "不等于"
	case OpContains:
		return "包含"
	case OpNotContains:
		return "不包含"
	case OpStartsWith:
		return "开头是"
	case OpGT:
		return "大于"
	case OpGTE:
		return "≥"
	case OpLT:
		return "小于"
	case OpLTE:
		return "≤"
	case OpIsTrue:
		return "是"
	case OpIsFalse:
		return "否"
	case OpHasTag:
		return "包含标签"
	case OpNotHasTag:
		return "不含标签"
	case OpHasAnyTag:
		return "已有任意标签"
	case OpHasNoTag:
		return "尚未打标"
	default:
		return string(op)
	}
}

// OperatorNeedsValue reports whether op consumes a user-supplied literal value.
func OperatorNeedsValue(op Operator) bool {
	return op != OpIsTrue && op != OpIsFalse && op != OpHasAnyTag && op != OpHasNoTag
}

// LookupField returns the allow-listed FieldSpec for f.
func LookupField(f Field) (FieldSpec, bool) {
	for _, spec := range AllFields {
		if spec.Field == f {
			return spec, true
		}
	}
	return FieldSpec{}, false
}

// SortOption exposes an allow-listed sort key paired with its UI label.
type SortOption struct {
	Key   string
	Label string
}

// AllSortOptions enumerates every safe ORDER BY choice for the visual rule editor.
var AllSortOptions = []SortOption{
	{Key: "added_at", Label: "入库时间"},
	{Key: "last_played_at", Label: "最近播放"},
	{Key: "play_count", Label: "播放次数"},
	{Key: "rating", Label: "评分"},
	{Key: "title", Label: "曲名"},
	{Key: "artist", Label: "艺人"},
	{Key: "duration_ms", Label: "时长"},
}

// Condition is a single allow-listed leaf predicate inside a RuleGroup.
type Condition struct {
	Field    Field    `json:"field"`
	Operator Operator `json:"op"`
	Value    string   `json:"value,omitempty"`
}

// RuleGroup recursively combines Conditions and nested child RuleGroups under LogicAll / LogicAny / LogicNone.
type RuleGroup struct {
	SchemaVersion int         `json:"schema_version,omitempty"`
	Logic         LogicOp     `json:"logic"`
	Conditions    []Condition `json:"conditions,omitempty"`
	Groups        []RuleGroup `json:"groups,omitempty"`
}

// DefaultRule returns a clean single-condition starter AST for new smart playlists.
func DefaultRule() RuleGroup {
	return RuleGroup{
		SchemaVersion: RuleSchemaVersion,
		Logic:         LogicAll,
		Conditions: []Condition{
			{Field: FieldLiked, Operator: OpIsTrue},
		},
	}
}

// ParseRule decodes raw JSON into a RuleGroup and enforces allow-list validation.
func ParseRule(raw string) (RuleGroup, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DefaultRule(), nil
	}
	var g RuleGroup
	if err := json.Unmarshal([]byte(trimmed), &g); err != nil {
		return RuleGroup{}, fmt.Errorf("智能歌单规则 JSON 无效：%w", err)
	}
	if g.SchemaVersion == 0 {
		g.SchemaVersion = RuleSchemaVersion
	}
	if err := ValidateGroup(g); err != nil {
		return RuleGroup{}, err
	}
	return g, nil
}

// EncodeRule validates and serializes g to canonical JSON.
func EncodeRule(g RuleGroup) (string, error) {
	g.SchemaVersion = RuleSchemaVersion
	if err := ValidateGroup(g); err != nil {
		return "", err
	}
	raw, err := json.Marshal(g)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// ValidateGroup enforces logic enum, nesting depth, leaf count, field/operator allow-lists, and scalar syntax.
func ValidateGroup(g RuleGroup) error {
	count := 0
	return validateGroupRec(g, 1, &count)
}

func validateGroupRec(g RuleGroup, depth int, count *int) error {
	if depth > MaxGroupDepth {
		return fmt.Errorf("条件分组嵌套层数超过上限（最多 %d 层）", MaxGroupDepth)
	}
	switch g.Logic {
	case LogicAll, LogicAny, LogicNone:
	default:
		return fmt.Errorf("不支持的逻辑运算符 %q（仅允许 all / any / none）", g.Logic)
	}
	for _, cond := range g.Conditions {
		*count++
		if *count > MaxConditionCount {
			return fmt.Errorf("条件总数超过上限（最多 %d 条）", MaxConditionCount)
		}
		if err := validateCondition(cond); err != nil {
			return err
		}
	}
	for _, sub := range g.Groups {
		if err := validateGroupRec(sub, depth+1, count); err != nil {
			return err
		}
	}
	return nil
}

func validateCondition(c Condition) error {
	spec, ok := LookupField(c.Field)
	if !ok {
		return fmt.Errorf("不允许筛选字段 %q", c.Field)
	}
	opOK := false
	for _, allowed := range spec.Operators {
		if allowed == c.Operator {
			opOK = true
			break
		}
	}
	if !opOK {
		return fmt.Errorf("字段 %q 不支持运算符 %q", c.Field, c.Operator)
	}
	if !OperatorNeedsValue(c.Operator) {
		return nil
	}
	val := strings.TrimSpace(c.Value)
	if val == "" {
		return fmt.Errorf("字段“%s”的条件值不能为空", spec.Label)
	}
	if spec.Kind == KindNumber {
		n, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			return fmt.Errorf("字段“%s”的值 %q 必须是整数", spec.Label, val)
		}
		if c.Field == FieldRating && (n < 0 || n > 5) {
			return errors.New("评分筛选值必须在 0–5 之间")
		}
		if n < 0 {
			return fmt.Errorf("字段“%s”的值不能为负数", spec.Label)
		}
	}
	return nil
}

// BuiltinPresets returns the four default smart playlists seeded once on first Phase 3 launch.
func BuiltinPresets() []domain.SmartPlaylist {
	mustJSON := func(g RuleGroup) string {
		raw, err := EncodeRule(g)
		if err != nil {
			panic(err)
		}
		return raw
	}
	return []domain.SmartPlaylist{
		{
			Name:     "红心收藏",
			RuleJSON: mustJSON(RuleGroup{Logic: LogicAll, Conditions: []Condition{{Field: FieldLiked, Operator: OpIsTrue}}}),
			SortBy:   "added_at",
			SortDir:  "desc",
		},
		{
			Name: "最近 7 天常听",
			RuleJSON: mustJSON(RuleGroup{Logic: LogicAll, Conditions: []Condition{
				{Field: FieldLastPlayedDaysAgo, Operator: OpLTE, Value: "7"},
				{Field: FieldPlayCount, Operator: OpGTE, Value: "2"},
			}}),
			SortBy:  "play_count",
			SortDir: "desc",
		},
		{
			Name: "高分但 30 天未听",
			RuleJSON: mustJSON(RuleGroup{Logic: LogicAll, Conditions: []Condition{
				{Field: FieldRating, Operator: OpGTE, Value: "4"},
				{Field: FieldLastPlayedDaysAgo, Operator: OpGTE, Value: "30"},
			}}),
			SortBy:  "rating",
			SortDir: "desc",
		},
		{
			Name:     "尚未打标",
			RuleJSON: mustJSON(RuleGroup{Logic: LogicAll, Conditions: []Condition{{Field: FieldTag, Operator: OpHasNoTag}}}),
			SortBy:   "added_at",
			SortDir:  "desc",
		},
	}
}
