package smartplaylist

import (
	"strings"
	"testing"
	"time"
)

func TestCompileNestedRulesAndParams(t *testing.T) {
	now := time.Unix(1_700_000_000, 0).UTC()
	rule := RuleGroup{
		Logic: LogicAll,
		Conditions: []Condition{
			{Field: FieldLiked, Operator: OpIsTrue},
			{Field: FieldDurationMS, Operator: OpGTE, Value: "180"},
			{Field: FieldTitle, Operator: OpContains, Value: "100%_live\\mix"},
		},
		Groups: []RuleGroup{
			{
				Logic: LogicAny,
				Conditions: []Condition{
					{Field: FieldTag, Operator: OpHasTag, Value: "Mood/Night"},
					{Field: FieldRating, Operator: OpGTE, Value: "4"},
				},
			},
			{
				Logic: LogicNone,
				Conditions: []Condition{
					{Field: FieldSourceID, Operator: OpEq, Value: "mock"},
				},
			},
		},
	}

	compiled, err := Compile(Spec{
		Rule:       rule,
		SortBy:     "play_count",
		SortDir:    "desc",
		LimitCount: 50,
	}, now)
	if err != nil {
		t.Fatalf("Compile() unexpected error: %v", err)
	}
	if !strings.Contains(compiled.SelectSQL, "ORDER BY m.play_count DESC") {
		t.Fatalf("unexpected ORDER BY in SQL: %s", compiled.SelectSQL)
	}
	if !strings.Contains(compiled.SelectSQL, "NOT ((LOWER(t.source_id) = ?))") {
		t.Fatalf("missing LogicNone predicate in SQL: %s", compiled.SelectSQL)
	}
	if strings.Contains(compiled.SelectSQL, "100%") || strings.Contains(compiled.SelectSQL, "Mood/Night") {
		t.Fatalf("literal user value leaked into SQL text: %s", compiled.SelectSQL)
	}
	// Args order: duration_ms (180000), title like pattern, tag lowercase, rating (4), source_id ("mock") + limit (50).
	if len(compiled.CountArgs) != 5 {
		t.Fatalf("expected 5 count args, got %d (%v)", len(compiled.CountArgs), compiled.CountArgs)
	}
	if compiled.CountArgs[0] != int64(180_000) {
		t.Fatalf("expected duration scaled to 180000 ms, got %#v", compiled.CountArgs[0])
	}
	if compiled.CountArgs[1] != `%100\%\_live\\mix%` {
		t.Fatalf("unexpected escaped LIKE pattern: %#v", compiled.CountArgs[1])
	}
	if compiled.CountArgs[2] != "mood/night" {
		t.Fatalf("expected lowercased tag param, got %#v", compiled.CountArgs[2])
	}
	if len(compiled.SelectArgs) != 6 || compiled.SelectArgs[5] != int64(50) {
		t.Fatalf("unexpected select args: %#v", compiled.SelectArgs)
	}
}

func TestCompileDayPredicatesIncludeNullForGTE(t *testing.T) {
	now := time.Unix(100*86400, 0).UTC()
	compiled, err := Compile(Spec{
		Rule: RuleGroup{
			Logic: LogicAll,
			Conditions: []Condition{
				{Field: FieldLastPlayedDaysAgo, Operator: OpGTE, Value: "30"},
				{Field: FieldAddedDaysAgo, Operator: OpLTE, Value: "7"},
			},
		},
	}, now)
	if err != nil {
		t.Fatalf("Compile() unexpected error: %v", err)
	}
	if !strings.Contains(compiled.CountSQL, "m.last_played_at IS NULL OR m.last_played_at <= ?") {
		t.Fatalf("expected NULL inclusion for >= N days ago, got %s", compiled.CountSQL)
	}
	if !strings.Contains(compiled.CountSQL, "m.added_at IS NOT NULL AND m.added_at >= ?") {
		t.Fatalf("expected non-NULL check for <= N days ago, got %s", compiled.CountSQL)
	}
	if compiled.CountArgs[0] != int64(70*86400) || compiled.CountArgs[1] != int64(93*86400) {
		t.Fatalf("unexpected cutoffs: %#v", compiled.CountArgs)
	}
}

func TestCompileRejectsUnsafeAndInvalidSpecs(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	deep := RuleGroup{Logic: LogicAll}
	for range MaxGroupDepth {
		deep = RuleGroup{Logic: LogicAll, Groups: []RuleGroup{deep}}
	}

	cases := []struct {
		name string
		spec Spec
	}{
		{
			name: "sqli field",
			spec: Spec{Rule: RuleGroup{Logic: LogicAll, Conditions: []Condition{{Field: "title = 1 OR 1=1 --", Operator: OpEq, Value: "x"}}}},
		},
		{
			name: "disallowed operator for bool",
			spec: Spec{Rule: RuleGroup{Logic: LogicAll, Conditions: []Condition{{Field: FieldLiked, Operator: OpEq, Value: "1"}}}},
		},
		{
			name: "sqli logic",
			spec: Spec{Rule: RuleGroup{Logic: "all) OR (1=1"}},
		},
		{
			name: "sqli sort column",
			spec: Spec{Rule: DefaultRule(), SortBy: "rating DESC; DROP TABLE tracks; --"},
		},
		{
			name: "sqli sort direction",
			spec: Spec{Rule: DefaultRule(), SortDir: "desc; delete from tags"},
		},
		{
			name: "empty required value",
			spec: Spec{Rule: RuleGroup{Logic: LogicAll, Conditions: []Condition{{Field: FieldArtist, Operator: OpContains, Value: "   "}}}},
		},
		{
			name: "rating above 5",
			spec: Spec{Rule: RuleGroup{Logic: LogicAll, Conditions: []Condition{{Field: FieldRating, Operator: OpGTE, Value: "6"}}}},
		},
		{
			name: "negative duration",
			spec: Spec{Rule: RuleGroup{Logic: LogicAll, Conditions: []Condition{{Field: FieldDurationMS, Operator: OpGT, Value: "-1"}}}},
		},
		{
			name: "limit over cap",
			spec: Spec{Rule: DefaultRule(), LimitCount: MaxLimitCount + 1},
		},
		{
			name: "excessive nesting depth",
			spec: Spec{Rule: deep},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Compile(tc.spec, now); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestBuiltinPresetsCompileAndRoundTrip(t *testing.T) {
	now := time.Now()
	presets := BuiltinPresets()
	if len(presets) != 4 {
		t.Fatalf("expected 4 builtin presets, got %d", len(presets))
	}
	for _, p := range presets {
		rule, err := ParseRule(p.RuleJSON)
		if err != nil {
			t.Fatalf("preset %q ParseRule failed: %v", p.Name, err)
		}
		if _, err := Compile(Spec{Rule: rule, SortBy: p.SortBy, SortDir: p.SortDir, LimitCount: p.LimitCount}, now); err != nil {
			t.Fatalf("preset %q Compile failed: %v", p.Name, err)
		}
	}
}
