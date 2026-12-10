package ui

import (
	"fmt"
	"strconv"
	"strings"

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
	id         int64
	name       string
	sortBy     string
	sortLabel  string
	sortDir    string
	limitText  string
	root       *smartDraftGroup
	localError string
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
	d.id = 0
	d.name = "新建智能歌单"
	d.sortBy = "added_at"
	d.sortLabel = sortLabelForKey("added_at")
	d.sortDir = "desc"
	d.limitText = ""
	d.root = d.fromGroup(smartplaylist.DefaultRule())
	d.localError = ""
}

func (d *smartEditorDraft) sync(st domain.SmartPlaylistsState) {
	if st.SelectedID == -1 {
		if d.root == nil {
			d.startNew()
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

func (s *Shell) renderSmartPlaylistsPage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	st := snap.SmartPlaylists
	s.smartDraft.sync(st)

	mygoui.Row(c.Key("smart-layout")).FillWidth().Gap(tok.Metrics.SpaceMD).AlignItems(mygoui.Start).Children(func() {
		left := mygoui.Column(c.Key("smart-sidebar-card")).
			Width(232).
			Shrink(0).
			Padding(16, 16, 16, 16).
			Gap(10).
			Background(toColor(pal.cardBg)).
			Border(1, toColor(pal.border)).
			Radius(tok.Metrics.RadiusLG).
			Transition(mp.surfaceColors)
		if pal.hasWallpaper {
			left.Shadow(0, 4, 20, 0, toColor(pal.cardShadow))
		}
		left.Children(func() {
			mygoui.Row(c.Key("smart-side-head")).FillWidth().AlignItems(mygoui.Center).Children(func() {
				mygoui.Text(c, "已保存规则").FontSize(tok.Metrics.FontXS).FontWeight(600).TextColor(toColor(pal.textMuted))
				mygoui.Spacer(c)
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-smart-new", "+ 新建", st.SelectedID == -1, func() {
					s.smartDraft.startNew()
					s.dispatch(domain.Action{Kind: domain.ActionSelectSmartPlaylist, Int64Value: -1})
					if sp, err := s.smartDraft.buildDomain(); err == nil {
						s.dispatch(domain.Action{Kind: domain.ActionPreviewSmartPlaylist, SmartPlaylist: &sp})
					}
				})
			})
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))
			for _, item := range st.Items {
				sp := item
				isSel := st.SelectedID == sp.ID
				row := mygoui.Box(c.Key(fmt.Sprintf("sp-nav-%d", sp.ID))).
					FillWidth().
					ClipX().
					Padding(9, 12, 9, 12).
					Radius(tok.Metrics.RadiusSM).
					Cursor(mygoui.CursorPointer).
					Role(mygoui.RoleButton).
					Label("选择智能歌单 " + sp.Name).
					Focusable()
				bg := theme.Color{}
				border := theme.Color{}
				switch {
				case isSel:
					bg = pal.accentSoft
					border = pal.accentBorder
				case row.Hovered():
					bg = pal.surfaceHover
				}
				row.Background(toColor(bg)).Border(1, toColor(border)).Transition(mp.hoverColors)
				row.OnClick(func() {
					s.smartDraft.loadSaved(sp)
					s.dispatch(domain.Action{Kind: domain.ActionSelectSmartPlaylist, Int64Value: sp.ID})
				})
				row.Children(func() {
					mygoui.Text(c, sp.Name).FillWidth().SingleLine().FontSize(tok.Metrics.FontBody).FontWeight(450).TextColor(toColor(pal.textPrimary))
				})
			}
		})

		right := mygoui.Column(c.Key("smart-editor-col")).Grow(1).MinWidth(0).Gap(tok.Metrics.SpaceMD)
		right.Children(func() {
			editor := s.newSurfaceCard(c.Key("smart-editor-card"), tok, pal, mp)
			editor.Children(func() {
				mygoui.Row(c.Key("smart-name-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Children(func() {
					mygoui.Text(c, "名称").Width(40).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
					mygoui.TextInput(c.Key("smart-name-input"), &s.smartDraft.name).
						Grow(1).
						MinWidth(0).
						Placeholder("智能歌单名称").
						Label("智能歌单名称").
						OnChange(func() { s.smartDraft.dirty = true })
				})

				if s.smartDraft.root != nil {
					s.renderSmartGroup(c, tok, pal, mp, s.smartDraft.root, 1, nil)
				}

				sortLabels := smartSortLabels()
				mygoui.Row(c.Key("smart-sort-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Wrap().Children(func() {
					mygoui.Text(c, "排序").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
					mygoui.Select(c.Key("smart-sort-select"), &s.smartDraft.sortLabel, sortLabels).
						OnChange(func() {
							for _, o := range smartplaylist.AllSortOptions {
								if o.Label == s.smartDraft.sortLabel {
									s.smartDraft.sortBy = o.Key
									break
								}
							}
							s.triggerSmartPreview()
						})
					dirLabel := "降序"
					if s.smartDraft.sortDir == "asc" {
						dirLabel = "升序"
					}
					s.renderGhostButton(c, tok, pal, mp, "btn-smart-sort-dir", dirLabel, "切换排序方向", func() {
						if s.smartDraft.sortDir == "asc" {
							s.smartDraft.sortDir = "desc"
						} else {
							s.smartDraft.sortDir = "asc"
						}
						s.triggerSmartPreview()
					})
					mygoui.Text(c, "上限").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
					mygoui.TextInput(c.Key("smart-limit-input"), &s.smartDraft.limitText).
						Width(76).
						Placeholder("不限").
						Label("条数上限").
						OnChange(func() { s.triggerSmartPreview() })
				})

				errMsg := s.smartDraft.localError
				if errMsg == "" {
					errMsg = st.PreviewError
				}
				if errMsg != "" {
					mygoui.Text(c.Key("smart-err"), errMsg).FontSize(tok.Metrics.FontXS).TextColor(toColor(tok.Colors.Danger))
				}

				mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))
				mygoui.Row(c.Key("smart-actions-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Wrap().Children(func() {
					mygoui.Textf(c.Key("smart-hit-count"), "实时命中 %d 首", st.PreviewCount).
						FontSize(tok.Metrics.FontSM).
						FontWeight(500).
						TextColor(toColor(pal.accent))
					mygoui.Spacer(c)
					s.renderGhostButton(c, tok, pal, mp, "btn-smart-preview", "预览命中", "预览智能歌单命中结果", func() {
						s.triggerSmartPreview()
					})
					s.renderChoiceChip(c, tok, pal, mp, "", "btn-smart-save", "保存规则", true, func() {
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
						s.dispatch(domain.Action{Kind: domain.ActionSaveSmartPlaylist, SmartPlaylist: &sp})
					})
					if s.smartDraft.id > 0 {
						delID := s.smartDraft.id
						s.renderDangerGhostButton(c, tok, pal, mp, "btn-smart-delete", "删除", "删除当前智能歌单", func() {
							s.dispatch(domain.Action{Kind: domain.ActionDeleteSmartPlaylist, Int64Value: delID})
						})
					}
				})
			})

			mygoui.Row(c.Key("smart-results-head")).FillWidth().AlignItems(mygoui.Center).Children(func() {
				mygoui.Textf(c, "预览列表（%d 首）", len(st.Tracks)).FontSize(tok.Metrics.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
				mygoui.Spacer(c)
				if len(st.Tracks) > 0 {
					tracks := st.Tracks
					s.renderChoiceChip(c, tok, pal, mp, "", "btn-smart-play-all", "播放全部", true, func() {
						s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: tracks, Index: 0, SecondaryText: "smart"})
					})
				}
			})

			if len(st.Tracks) > 0 {
				s.renderCollectionTrackRows(c, tok, pal, mp, snap, "sp-tr", st.Tracks, "smart", 100)
			} else {
				empty := s.newSurfaceCard(c.Key("smart-results-empty"), tok, pal, mp)
				empty.Children(func() {
					mygoui.Text(c, "暂无曲目满足当前规则。").FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted))
				})
			}
		})
	})
}

func (s *Shell) renderSmartGroup(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, grp *smartDraftGroup, depth int, onRemove func()) {
	fieldLabels := smartFieldLabels()
	box := mygoui.Column(c.Key(fmt.Sprintf("sp-grp-%d", grp.id))).
		FillWidth().
		Padding(12, 12, 12, 14).
		Gap(8).
		Radius(tok.Metrics.RadiusSM).
		Background(toColor(pal.controlBg)).
		Border(1, toColor(pal.controlBorder))
	box.Children(func() {
		logicChoices := []struct {
			op    smartplaylist.LogicOp
			label string
		}{
			{smartplaylist.LogicAll, "且 (全部)"},
			{smartplaylist.LogicAny, "或 (任一)"},
			{smartplaylist.LogicNone, "非 (排除)"},
		}
		mygoui.Row(c.Key(fmt.Sprintf("sp-grp-head-%d", grp.id))).FillWidth().Gap(6).AlignItems(mygoui.Center).Wrap().Children(func() {
			for _, lc := range logicChoices {
				choice := lc
				s.renderChoiceChip(c, tok, pal, mp, fmt.Sprintf("sp-logic-%d", grp.id), fmt.Sprintf("sp-logic-%d-%s", grp.id, choice.op), choice.label, grp.logic == choice.op, func() {
					grp.logic = choice.op
					s.triggerSmartPreview()
				})
			}
			mygoui.Spacer(c)
			s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("sp-add-cond-%d", grp.id), "+ 条件", "添加筛选条件", func() {
				grp.conditions = append(grp.conditions, s.smartDraft.newCond(smartplaylist.Condition{
					Field:    smartplaylist.FieldTitle,
					Operator: smartplaylist.OpContains,
				}))
				s.smartDraft.dirty = true
			})
			if depth < maxUISmartGroupDepth {
				s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("sp-add-grp-%d", grp.id), "+ 子分组", "添加嵌套条件分组", func() {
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
				s.renderDangerGhostButton(c, tok, pal, mp, fmt.Sprintf("sp-rm-grp-%d", grp.id), "移除分组", "移除嵌套条件分组", onRemove)
			}
		})

		if len(grp.conditions) == 0 && len(grp.groups) == 0 {
			mygoui.Text(c, "空分组（匹配全部在库可用曲目），可点击“+ 条件”添加约束。").
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textMuted))
		}

		for i, cond := range grp.conditions {
			idx := i
			node := cond
			spec, _ := smartplaylist.LookupField(node.field)
			opLabels := make([]string, len(spec.Operators))
			for oi, op := range spec.Operators {
				opLabels[oi] = smartplaylist.OperatorLabel(op)
			}
			mygoui.Row(c.Key(fmt.Sprintf("sp-cond-%d", node.id))).FillWidth().Gap(6).AlignItems(mygoui.Center).Wrap().Children(func() {
				mygoui.Select(c.Key(fmt.Sprintf("sp-field-%d", node.id)), &node.fieldLabel, fieldLabels).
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
				mygoui.Select(c.Key(fmt.Sprintf("sp-op-%d", node.id)), &node.opLabel, opLabels).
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
					mygoui.TextInput(c.Key(fmt.Sprintf("sp-val-%d", node.id)), &node.value).
						Grow(1).
						MinWidth(120).
						Placeholder(placeholder).
						Label("条件值").
						OnChange(func() { s.triggerSmartPreview() }).
						OnSubmit(func() { s.triggerSmartPreview() })
				}
				s.renderDangerGhostButton(c, tok, pal, mp, fmt.Sprintf("sp-rm-cond-%d", node.id), "×", "移除该条件", func() {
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
			s.renderSmartGroup(c, tok, pal, mp, child, depth+1, func() {
				if idx >= 0 && idx < len(grp.groups) {
					grp.groups = append(grp.groups[:idx], grp.groups[idx+1:]...)
					s.triggerSmartPreview()
				}
			})
		}
	})
}
