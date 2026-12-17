package ui

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

func (s *Shell) renderSoundCard(tok theme.Tokens, pal uiPalette, mp motionProfile, sound domain.SoundSettings) {
	m := tok.Metrics
	if s.lastSound != sound {
		for i, v := range sound.Bands {
			s.soundSliders[i] = float64(v)
		}
		s.soundSliders[5] = float64(sound.Preamp)
		s.soundSliders[6] = float64(sound.Balance)
		s.lastSound = sound
	}
	apply := func(next domain.SoundSettings) { s.dispatch(domain.Action{Kind: domain.ActionSetSound, Sound: next}) }
	s.renderSettingsCard(tok, pal, mp, "sound-card", "均衡器与声道", func() {
		mygoui.Row().Key("sound-tools").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(m.SpaceSM), style.Align(style.Center)).Children(func() {
			label := "开启音效"
			if sound.Enabled {
				label = "关闭音效"
			}
			s.renderChoiceChip(tok, pal, mp, "", "sound-enable", label, sound.Enabled, func() { next := sound; next.Enabled = !next.Enabled; apply(next) })
			s.renderChoiceChip(tok, pal, mp, "", "sound-mono", "单声道", sound.Mono, func() { next := sound; next.Mono = !next.Mono; next.Enabled = true; apply(next) })
			s.renderGhostButton(tok, pal, mp, "sound-reset", "恢复默认", "重置全部音效", func() { apply(domain.SoundSettings{}) })
		})

		mygoui.Text("选择预设或调节滑块即启用音效。提升频段时，可降低前级以减少失真。").Key("sound-note").Style(style.FontSize(m.FontSM), style.TextColor(toColor(pal.textSecondary)))

		mygoui.Row().Key("sound-presets").Style(style.Width(style.Fill), style.Gap(m.SpaceXS), style.Wrap(true)).Children(func() {
			for _, p := range []struct {
				name  string
				bands [5]int
				pre   int
			}{
				{"平直", [5]int{}, 0}, {"低音增强", [5]int{5, 3, 0, 0, 0}, -5}, {"人声", [5]int{-2, -1, 3, 2, 0}, -3}, {"摇滚", [5]int{4, 1, -2, 2, 4}, -4}, {"清亮", [5]int{-1, 0, 1, 3, 4}, -4},
			} {
				s.renderChoiceChip(tok, pal, mp, "", "preset-"+p.name, p.name, sound.Enabled && sound.Bands == p.bands && sound.Preamp == p.pre, func() { next := sound; next.Enabled = true; next.Bands = p.bands; next.Preamp = p.pre; apply(next) })
			}
		})
		for i, label := range [...]string{"60 Hz", "250 Hz", "1 kHz", "4 kHz", "12 kHz", "前级增益", "左右平衡"} {
			mygoui.Row().Key("sound-"+label).Style(style.Width(style.Fill), style.Gap(m.SpaceMD), style.Align(style.Center)).Children(func() {
				bound := 12.0
				if i == 6 {
					bound = 100
				}

				mygoui.Text(label).Key("name").Style(style.Width(m.FontBody*5), style.FontSize(m.FontBody), style.TextColor(toColor(pal.textPrimary)))

				soundSlidersSignal := mygoui.NewSignal(s.soundSliders[i])
				mygoui.Slider(soundSlidersSignal, -bound, bound).Key("level").OnPress(s.controlPress).Step(1).Style(style.MinWidth(0), style.Grow(1)).Label("调节" + label).OnChange(func() {
					s.soundSliders[i] = soundSlidersSignal.Peek()
					next := sound
					next.Enabled = true
					n := int(math.Round(s.soundSliders[i]))
					switch i {
					case 5:
						next.Preamp = n
					case 6:
						next.Balance = n
					default:
						next.Bands[i] = n
					}
					apply(next)
				})

				mygoui.Text(func() string {
					value := int(math.Round(soundSlidersSignal.Get()))
					switch {
					case i != 6:
						return fmt.Sprintf("%+d dB", value)
					case value < 0:
						return fmt.Sprintf("左 %d%%", -value)
					case value > 0:
						return fmt.Sprintf("右 %d%%", value)
					default:
						return "居中"
					}
				}).Key("value").Style(style.Width(m.FontBody*5), style.TextAlign(style.End), style.FontSize(m.FontSM), style.TextColor(toColor(pal.textSecondary)))
			})
		}
	})
}
