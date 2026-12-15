package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/smartplaylist"
	"musicforev/internal/theme"
)

const maxUISmartGroupDepth = 4

type smartDraftCond struct {
	id         int
	field      smartplaylist.Field
	fieldLabel string
	op         smartplaylist.Operator
	opLabel    string
	value      string
}

type smartDraftGroup struct {
	id         int
	logic      smartplaylist.LogicOp
	conditions []*smartDraftCond
	groups     []*smartDraftGroup
}

type smartEditorDraft struct {
	seq        int
	loadedID   int64
	loadedSig  string
	dirty      bool
	open       bool
	id         int64
	name       string
	sortBy     string
	sortLabel  string
	sortDir    string
	limitText  string
	root       *smartDraftGroup
	localError string
}

type smartQuickTemplate struct {
	label   string
	name    string
	rule    smartplaylist.RuleGroup
	sortBy  string
	sortDir string
}

var smartQuickTemplates = []smartQuickTemplate{
	{
		label:   "红心收藏",
		name:    "红心收藏",
		rule:    smartplaylist.RuleGroup{Logic: smartplaylist.LogicAll, Conditions: []smartplaylist.Condition{{Field: smartplaylist.FieldLiked, Operator: smartplaylist.OpIsTrue}}},
		sortBy:  "added_at",
		sortDir: "desc",
	},
	{
		label:   "高分 4★+",
		name:    "高分精选",
		rule:    smartplaylist.RuleGroup{Logic: smartplaylist.LogicAll, Conditions: []smartplaylist.Condition{{Field: smartplaylist.FieldRating, Operator: smartplaylist.OpGTE, Value: "4"}}},
		sortBy:  "rating",
		sortDir: "desc",
	},
	{
		label: "近 7 天常听",
		name:  "近 7 天常听",
		rule: smartplaylist.RuleGroup{Logic: smartplaylist.LogicAll, Conditions: []smartplaylist.Condition{
			{Field: smartplaylist.FieldLastPlayedDaysAgo, Operator: smartplaylist.OpLTE, Value: "7"},
			{Field: smartplaylist.FieldPlayCount, Operator: smartplaylist.OpGTE, Value: "2"},
		}},
		sortBy:  "play_count",
		sortDir: "desc",
	},
	{
		label:   "尚未打标",
		name:    "待整理曲目",
		rule:    smartplaylist.RuleGroup{Logic: smartplaylist.LogicAll, Conditions: []smartplaylist.Condition{{Field: smartplaylist.FieldTag, Operator: smartplaylist.OpHasNoTag}}},
		sortBy:  "added_at",
		sortDir: "desc",
	},
	{
		label:   "长曲 ≥ 4 分",
		name:    "长篇器乐 / 组曲",
		rule:    smartplaylist.RuleGroup{Logic: smartplaylist.LogicAll, Conditions: []smartplaylist.Condition{{Field: smartplaylist.FieldDurationMS, Operator: smartplaylist.OpGTE, Value: "240"}}},
		sortBy:  "duration_ms",
		sortDir: "desc",
	},
}

func smartFieldLabels() []string {
	out := make([]string, len(smartplaylist.AllFields))
	for i, f := range smartplaylist.AllFields {
		out[i] = f.Label
	}
	return out
}

func smartSortLabels() []string {
	out := make([]string, len(smartplaylist.AllSortOptions))
	for i, o := range smartplaylist.AllSortOptions {
		out[i] = o.Label
	}
	return out
}

func sortLabelForKey(key string) string {
	for _, o := range smartplaylist.AllSortOptions {
		if o.Key == key {
			return o.Label
		}
	}
	return smartplaylist.AllSortOptions[0].Label
}

func describeSmartRule(g smartplaylist.RuleGroup) string {
	parts := make([]string, 0, len(g.Conditions)+len(g.Groups))
	for _, c := range g.Conditions {
		spec, ok := smartplaylist.LookupField(c.Field)
		lbl := string(c.Field)
		if ok {
			lbl = spec.Label
		}
		opLbl := smartplaylist.OperatorLabel(c.Operator)
		if smartplaylist.OperatorNeedsValue(c.Operator) && strings.TrimSpace(c.Value) != "" {
			parts = append(parts, fmt.Sprintf("%s %s %s", lbl, opLbl, strings.TrimSpace(c.Value)))
		} else {
			parts = append(parts, fmt.Sprintf("%s %s", lbl, opLbl))
		}
	}
	for _, sub := range g.Groups {
		if subDesc := describeSmartRule(sub); subDesc != "" {
			parts = append(parts, "("+subDesc+")")
		}
	}
	if len(parts) == 0 {
		return "全部在库可用曲目"
	}
	switch g.Logic {
	case smartplaylist.LogicAny:
		return strings.Join(parts, " 或 ")
	case smartplaylist.LogicNone:
		return "排除：" + strings.Join(parts, " / ")
	default:
		return strings.Join(parts, " 且 ")
	}
}

func (d *smartEditorDraft) nextID() int {
	d.seq++
	return d.seq
}

func (d *smartEditorDraft) newCond(cond smartplaylist.Condition) *smartDraftCond {
	spec, ok := smartplaylist.LookupField(cond.Field)
	if !ok {
		spec = smartplaylist.AllFields[0]
		cond.Field = spec.Field
	}
	op := cond.Operator
	validOp := false
	for _, allowed := range spec.Operators {
		if allowed == op {
			validOp = true
			break
		}
	}
	if !validOp {
		op = spec.Operators[0]
	}
	return &smartDraftCond{
		id:         d.nextID(),
		field:      spec.Field,
		fieldLabel: spec.Label,
		op:         op,
		opLabel:    smartplaylist.OperatorLabel(op),
		value:      cond.Value,
	}
}

func (d *smartEditorDraft) fromGroup(g smartplaylist.RuleGroup) *smartDraftGroup {
	logic := g.Logic
	if logic != smartplaylist.LogicAll && logic != smartplaylist.LogicAny && logic != smartplaylist.LogicNone {
		logic = smartplaylist.LogicAll
	}
	node := &smartDraftGroup{
		id:         d.nextID(),
		logic:      logic,
		conditions: make([]*smartDraftCond, 0, len(g.Conditions)),
		groups:     make([]*smartDraftGroup, 0, len(g.Groups)),
	}
	for _, c := range g.Conditions {
		node.conditions = append(node.conditions, d.newCond(c))
	}
	for _, sub := range g.Groups {
		node.groups = append(node.groups, d.fromGroup(sub))
	}
	return node
}

func (g *smartDraftGroup) toAST() smartplaylist.RuleGroup {
	out := smartplaylist.RuleGroup{
		Logic:      g.logic,
		Conditions: make([]smartplaylist.Condition, 0, len(g.conditions)),
		Groups:     make([]smartplaylist.RuleGroup, 0, len(g.groups)),
	}
	for _, c := range g.conditions {
		val := strings.TrimSpace(c.value)
		if !smartplaylist.OperatorNeedsValue(c.op) {
			val = ""
		}
		out.Conditions = append(out.Conditions, smartplaylist.Condition{
			Field:    c.field,
			Operator: c.op,
			Value:    val,
		})
	}
	for _, sub := range g.groups {
		out.Groups = append(out.Groups, sub.toAST())
	}
	return out
}

func (d *smartEditorDraft) loadSaved(sp domain.SmartPlaylist) {
	rule, err := smartplaylist.ParseRule(sp.RuleJSON)
	if err != nil {
		rule = smartplaylist.DefaultRule()
	}
	sortBy := sp.SortBy
	if sortBy == "" {
		sortBy = "added_at"
	}
	sortDir := strings.ToLower(sp.SortDir)
	if sortDir != "asc" {
		sortDir = "desc"
	}
	limitText := ""
	if sp.LimitCount > 0 {
		limitText = strconv.Itoa(sp.LimitCount)
	}
	d.loadedID = sp.ID
	d.loadedSig = fmt.Sprintf("%s|%s|%s|%s|%d", sp.Name, sp.RuleJSON, sortBy, sortDir, sp.LimitCount)
	d.dirty = false
	d.open = false
	d.id = sp.ID
	d.name = sp.Name
	d.sortBy = sortBy
	d.sortLabel = sortLabelForKey(sortBy)
	d.sortDir = sortDir
	d.limitText = limitText
	d.root = d.fromGroup(rule)
	d.localError = ""
}

func (d *smartEditorDraft) startNew() {
	d.loadedID = -1
	d.loadedSig = ""
	d.dirty = true
	d.open = true
	d.id = 0
	d.name = "新建智能歌单"
	d.sortBy = "added_at"
	d.sortLabel = sortLabelForKey("added_at")
	d.sortDir = "desc"
	d.limitText = ""
	d.root = d.fromGroup(smartplaylist.DefaultRule())
	d.localError = ""
}

func (d *smartEditorDraft) applyTemplate(tpl smartQuickTemplate) {
	if d.id == 0 || strings.TrimSpace(d.name) == "" || d.name == "新建智能歌单" {
		d.name = tpl.name
	}
	d.sortBy = tpl.sortBy
	d.sortLabel = sortLabelForKey(tpl.sortBy)
	d.sortDir = tpl.sortDir
	d.root = d.fromGroup(tpl.rule)
	d.dirty = true
	d.localError = ""
}

func (d *smartEditorDraft) sync(st domain.SmartPlaylistsState) {
	if st.SelectedID == -1 {
		// Enter a fresh draft only when coming from a saved playlist. Re-asserting
		// it every frame would immediately reopen the editor after "收起规则".
		if d.root == nil || d.loadedID != -1 {
			d.startNew()
			d.open = true
		}
		return
	}
	for _, sp := range st.Items {
		if sp.ID == st.SelectedID {
			sig := fmt.Sprintf("%s|%s|%s|%s|%d", sp.Name, sp.RuleJSON, sp.SortBy, sp.SortDir, sp.LimitCount)
			if d.root == nil || d.loadedID != sp.ID || (!d.dirty && d.loadedSig != sig) {
				d.loadSaved(sp)
			}
			return
		}
	}
	if len(st.Items) > 0 {
		d.loadSaved(st.Items[0])
		return
	}
	if d.id > 0 || d.loadedID != -1 {
		// The saved playlist this draft was editing has been deleted (the host
		// publishes SelectedID 0 with no items). Drop the stale ID/name/rules so
		// the header cannot claim a deleted playlist exists, "保存规则" cannot
		// resurrect it, and "删除" cannot target a nonexistent row.
		d.startNew()
		d.open = false
	} else if d.root == nil {
		d.startNew()
	}
}

func (d *smartEditorDraft) buildDomain() (domain.SmartPlaylist, error) {
	if d.root == nil {
		return domain.SmartPlaylist{}, fmt.Errorf("规则尚未初始化")
	}
	limit := 0
	if trimmed := strings.TrimSpace(d.limitText); trimmed != "" {
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 0 || n > smartplaylist.MaxLimitCount {
			return domain.SmartPlaylist{}, fmt.Errorf("条数上限需为 0–%d 的整数（留空表示不限）", smartplaylist.MaxLimitCount)
		}
		limit = n
	}
	ruleJSON, err := smartplaylist.EncodeRule(d.root.toAST())
	if err != nil {
		return domain.SmartPlaylist{}, err
	}
	return domain.SmartPlaylist{
		ID:         d.id,
		Name:       strings.TrimSpace(d.name),
		RuleJSON:   ruleJSON,
		SortBy:     d.sortBy,
		SortDir:    d.sortDir,
		LimitCount: limit,
	}, nil
}

func (s *Shell) triggerSmartPreview() {
	s.smartDraft.dirty = true
	sp, err := s.smartDraft.buildDomain()
	if err != nil {
		s.smartDraft.localError = err.Error()
		return
	}
	s.smartDraft.localError = ""
	s.dispatch(domain.Action{Kind: domain.ActionPreviewSmartPlaylist, SmartPlaylist: &sp})
}

func (s *Shell) renderSmartPlaylistsPage(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	st := snap.SmartPlaylists
	s.smartDraft.sync(st)

	displayTitle := strings.TrimSpace(s.smartDraft.name)
	if displayTitle == "" {
		displayTitle = "智能歌单"
	}
	ruleSummary := "自动按规则筛选曲库"
	if s.smartDraft.root != nil {
		ruleSummary = describeSmartRule(s.smartDraft.root.toAST())
	}
	dirText := "降序"
	if s.smartDraft.sortDir == "asc" {
		dirText = "升序"
	}

	mygoui.Column().Key("smart-layout").Style(style.Width(style.Fill), style.Gap(20)).Children(func() {
		// Clean playlist-first header: title + human-readable rule summary + Play All + Edit Rules toggle.
		mygoui.Row().Key("smart-header").Style(style.Width(style.Fill), style.Gap(16), style.Align(style.End), style.Wrap(true)).Children(func() {
			mygoui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(220), style.Gap(6)).Children(func() {
				titleEl := mygoui.Text(displayTitle).Style(style.FontSize(tok.Metrics.FontTitle), style.FontWeight(700), style.TextColor(toColor(pal.textPrimary)))
				applyBackdropTextShadow(titleEl, pal, 10)

				subEl := mygoui.Textf("%s · 命中 %d 首 · 按%s%s",
					ruleSummary, st.PreviewCount, sortLabelForKey(s.smartDraft.sortBy), dirText).Key("smart-rule-summary").
					Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)), style.LineHeight(1.5))
				applyBackdropTextShadow(subEl, pal, 7)
			})
			mygoui.Row().Key("smart-header-actions").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				if len(st.Tracks) > 0 {
					tracks := st.Tracks
					s.renderAccentPillButton(tok, pal, mp, "btn-smart-play-all", iconPlay, "播放全部", "播放智能歌单 "+displayTitle, func() {
						s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: tracks, Index: 0, SecondaryText: "smart"})
					})
				}
				editLabel := "编辑规则"
				if s.smartDraft.open {
					editLabel = "收起规则"
				}
				s.renderChoiceChip(tok, pal, mp, "", "btn-smart-toggle-editor", editLabel, s.smartDraft.open, func() {
					s.smartDraft.open = !s.smartDraft.open
				})
				s.renderGhostButton(tok, pal, mp, "btn-smart-new", "+ 新建", "新建智能歌单规则", func() {
					s.smartDraft.startNew()
					s.dispatch(domain.Action{Kind: domain.ActionSelectSmartPlaylist, Int64Value: -1})
					if sp, err := s.smartDraft.buildDomain(); err == nil {
						s.dispatch(domain.Action{Kind: domain.ActionPreviewSmartPlaylist, SmartPlaylist: &sp})
					}
				})
			})
		})

		// Collapsible rule editor card (auto-expanded when creating a new playlist or clicking "编辑规则").

		if s.smartDraft.open {
			editor := s.newSurfaceCard(tok, pal, mp)
			editor.Children(func() {
				// One-click quick templates eliminate repetitive manual dropdown picking.
				mygoui.Row().Key("smart-templates-row").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
					mygoui.Text("常用模板").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
					for i, tpl := range smartQuickTemplates {
						item := tpl
						s.renderGhostButton(tok, pal, mp, fmt.Sprintf("smart-tpl-%d", i), item.label, "套用模板 "+item.label, func() {
							s.smartDraft.applyTemplate(item)
							s.triggerSmartPreview()
						})
					}
				})

				mygoui.Row().Key("smart-name-row").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					mygoui.Text("名称").Style(style.Width(40), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))

					s.draftInput(&s.smartDraft.name, mygoui.TextInput).
						Placeholder("给智能歌单起个名字").Key("smart-name-input").
						Style(style.Grow(1), style.MinWidth(0)).
						Label("智能歌单名称").
						OnChange(func() { s.smartDraft.dirty = true })
				})

				if s.smartDraft.root != nil {
					s.renderSmartGroup(tok, pal, mp, s.smartDraft.root, 1, nil)
				}

				sortLabels := smartSortLabels()
				mygoui.Row().Key("smart-sort-row").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					mygoui.Text("排序").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))

					s.draftSelect(&s.smartDraft.sortLabel, sortLabels).Key("smart-sort-select").
						OnChange(func() {
							for _, o := range smartplaylist.AllSortOptions {
								if o.Label == s.smartDraft.sortLabel {
									s.smartDraft.sortBy = o.Key
									break
								}
							}
							s.triggerSmartPreview()
						})
					s.renderGhostButton(tok, pal, mp, "btn-smart-sort-dir", dirText, "切换排序方向", func() {
						if s.smartDraft.sortDir == "asc" {
							s.smartDraft.sortDir = "desc"
						} else {
							s.smartDraft.sortDir = "asc"
						}
						s.triggerSmartPreview()
					})

					mygoui.Text("上限").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))

					s.draftInput(&s.smartDraft.limitText, mygoui.TextInput).
						Placeholder("不限").Key("smart-limit-input").
						Style(style.Width(74)).
						Label("条数上限").
						OnChange(func() { s.triggerSmartPreview() })
				})

				errMsg := s.smartDraft.localError
				if errMsg == "" {
					errMsg = st.PreviewError
				}
				if errMsg != "" {
					mygoui.Text(errMsg).Key("smart-err").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(tok.Colors.Danger)))
				}

				mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider)))
				mygoui.Row().Key("smart-actions-row").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					mygoui.Textf("实时命中 %d 首", st.PreviewCount).Key("smart-hit-count").
						Style(style.FontSize(tok.Metrics.FontSM), style.FontWeight(500), style.TextColor(toColor(pal.accent)))
					mygoui.Spacer()
					if s.smartDraft.id > 0 {
						delID := s.smartDraft.id
						s.renderConfirmDangerButton(tok, pal, mp, fmt.Sprintf("btn-smart-delete-%d", delID), "删除", "确认删除？", "删除当前智能歌单", func() {
							s.smartDraft.open = false
							s.dispatch(domain.Action{Kind: domain.ActionDeleteSmartPlaylist, Int64Value: delID})
						})
					}
					s.renderChoiceChip(tok, pal, mp, "", "btn-smart-save", "保存规则", true, func() {
						sp, err := s.smartDraft.buildDomain()
						if err != nil {
							s.smartDraft.localError = err.Error()
							return
						}
						if sp.Name == "" {
							s.smartDraft.localError = "智能歌单名称不能为空"
							return
						}
						s.smartDraft.localError = ""
						s.smartDraft.dirty = false
						s.smartDraft.open = false
						s.dispatch(domain.Action{Kind: domain.ActionSaveSmartPlaylist, SmartPlaylist: &sp})
					})
				})
			})
		}

		// Primary focus: directly show matching songs ready to play!
		if len(st.Tracks) > 0 {
			s.renderCollectionTrackRows(tok, pal, mp, snap, "sp-tr", st.Tracks, "smart", 150)
		} else {
			empty := s.newSurfaceCard(tok, pal, mp)
			empty.Children(func() {
				mygoui.Text("暂无曲目满足当前规则。可点击右上角“编辑规则”调整条件，或在“歌曲”页给喜欢的歌点红心、评分或打标签。").
					Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)), style.LineHeight(1.6))
			})
		}
	})
}

func (s *Shell) renderSmartGroup(tok theme.Tokens, pal uiPalette, mp motionProfile, grp *smartDraftGroup, depth int, onRemove func()) {
	fieldLabels := smartFieldLabels()

	box := mygoui.Column().Key(fmt.Sprintf("sp-grp-%d", grp.id)).
		Style(style.Width(style.Fill), style.Padding(12, 12, 12, 14), style.Gap(8), style.Radius(tok.Metrics.RadiusSM), style.Background(toColor(pal.controlBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder)))
	box.Children(func() {
		logicChoices := []struct {
			op    smartplaylist.LogicOp
			label string
		}{
			{smartplaylist.LogicAll, "全部满足"},
			{smartplaylist.LogicAny, "任一满足"},
			{smartplaylist.LogicNone, "排除以下"},
		}
		mygoui.Row().Key(fmt.Sprintf("sp-grp-head-%d", grp.id)).Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
			for _, lc := range logicChoices {
				choice := lc
				s.renderChoiceChip(tok, pal, mp, fmt.Sprintf("sp-logic-%d", grp.id), fmt.Sprintf("sp-logic-%d-%s", grp.id, choice.op), choice.label, grp.logic == choice.op, func() {
					grp.logic = choice.op
					s.triggerSmartPreview()
				})
			}
			mygoui.Spacer()
			s.renderGhostButton(tok, pal, mp, fmt.Sprintf("sp-add-cond-%d", grp.id), "+ 条件", "添加筛选条件", func() {
				grp.conditions = append(grp.conditions, s.smartDraft.newCond(smartplaylist.Condition{
					Field:    smartplaylist.FieldTitle,
					Operator: smartplaylist.OpContains,
				}))
				s.triggerSmartPreview()
			})
			if depth < maxUISmartGroupDepth {
				s.renderGhostButton(tok, pal, mp, fmt.Sprintf("sp-add-grp-%d", grp.id), "+ 子分组", "添加嵌套条件分组", func() {
					grp.groups = append(grp.groups, &smartDraftGroup{
						id:    s.smartDraft.nextID(),
						logic: smartplaylist.LogicAny,
						conditions: []*smartDraftCond{
							s.smartDraft.newCond(smartplaylist.Condition{Field: smartplaylist.FieldTag, Operator: smartplaylist.OpHasAnyTag}),
						},
					})
					s.triggerSmartPreview()
				})
			}
			if onRemove != nil {
				s.renderDangerGhostButton(tok, pal, mp, fmt.Sprintf("sp-rm-grp-%d", grp.id), "移除分组", "移除嵌套条件分组", onRemove)
			}
		})

		if len(grp.conditions) == 0 && len(grp.groups) == 0 {
			mygoui.Text("空条件（匹配全部在库曲目），可点击“+ 条件”添加约束。").
				Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
		}

		for i, cond := range grp.conditions {
			idx := i
			node := cond
			spec, _ := smartplaylist.LookupField(node.field)
			opLabels := make([]string, len(spec.Operators))
			for oi, op := range spec.Operators {
				opLabels[oi] = smartplaylist.OperatorLabel(op)
			}
			mygoui.Row().Key(fmt.Sprintf("sp-cond-%d", node.id)).Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
				s.draftSelect(&node.fieldLabel, fieldLabels).Key(fmt.Sprintf("sp-field-%d", node.id)).
					OnChange(func() {
						for _, f := range smartplaylist.AllFields {
							if f.Label == node.fieldLabel {
								node.field = f.Field
								node.op = f.Operators[0]
								node.opLabel = smartplaylist.OperatorLabel(node.op)
								if !smartplaylist.OperatorNeedsValue(node.op) {
									node.value = ""
								}
								break
							}
						}
						s.triggerSmartPreview()
					})

				s.draftSelect(&node.opLabel, opLabels).Key(fmt.Sprintf("sp-op-%d", node.id)).
					OnChange(func() {
						for _, op := range spec.Operators {
							if smartplaylist.OperatorLabel(op) == node.opLabel {
								node.op = op
								if !smartplaylist.OperatorNeedsValue(op) {
									node.value = ""
								}
								break
							}
						}
						s.triggerSmartPreview()
					})
				if smartplaylist.OperatorNeedsValue(node.op) {
					placeholder := "输入筛选值"
					if spec.Kind == smartplaylist.KindNumber {
						placeholder = "整数"
					} else if spec.Field == smartplaylist.FieldTag {
						placeholder = "如 mood/night"
					}

					s.draftInput(&node.value, mygoui.TextInput).
						Placeholder(placeholder).
						OnSubmit(func() { s.triggerSmartPreview() }).Key(fmt.Sprintf("sp-val-%d", node.id)).
						Style(style.Grow(1), style.MinWidth(120)).
						Label("条件值").
						OnChange(func() { s.triggerSmartPreview() })

				}
				s.renderDangerGhostButton(tok, pal, mp, fmt.Sprintf("sp-rm-cond-%d", node.id), "×", "移除该条件", func() {
					if idx >= 0 && idx < len(grp.conditions) {
						grp.conditions = append(grp.conditions[:idx], grp.conditions[idx+1:]...)
						s.triggerSmartPreview()
					}
				})
			})
		}

		for i, sub := range grp.groups {
			idx := i
			child := sub
			s.renderSmartGroup(tok, pal, mp, child, depth+1, func() {
				if idx >= 0 && idx < len(grp.groups) {
					grp.groups = append(grp.groups[:idx], grp.groups[idx+1:]...)
					s.triggerSmartPreview()
				}
			})
		}
	})
}
