package ui

import (
	"time"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
)

// Dedicated match key types prevent cross-feature shared-element collisions.
type (
	navBgMatch  struct{}
	navBarMatch struct{}
	choiceMatch struct {
		group string
	}
)

// MyGo stores the Transition pointer in the resolved style. Reuse immutable
// profiles so identical controls share styles across rows and refreshes.
// Signals, window state and dynamic match keys never belong in these profiles.
type motionProfile = *motionStyles

type pageMotion struct {
	page, pageExit, eyebrow, eyebrowExit style.Attr
}

type motionStyles struct {
	reduced              bool
	navSpring            mygoui.Animation
	chipSpring           mygoui.Animation
	pageSpring           mygoui.Animation
	hoverPose            mygoui.Animation
	pressPose            mygoui.Animation
	pressTransition      style.Attr
	nudgeTransition      style.Attr
	surfaceColors        transitionSpec
	hoverColors          transitionSpec
	glyphSwap, glyphExit style.Attr
	navBackground        style.Attr
	forward, backward    pageMotion
	notice               transitionSpec
	overlay              transitionSpec
	queueDrawer          transitionSpec
	wallpaperCrossfade   transitionSpec
}

var (
	standardMotion = buildMotionProfile(false)
	reducedMotion  = buildMotionProfile(true)
)

func newMotionProfile(reduced bool) motionProfile {
	if reduced {
		return reducedMotion
	}
	return standardMotion
}

func buildMotionProfile(reduced bool) motionProfile {
	m := motionDefaults(reduced)
	m.navBackground = m.navBgTransition().attr()
	m.forward = m.pageMotion(1)
	m.backward = m.pageMotion(-1)
	return m
}

func (m *motionStyles) pageMotion(dir float32) pageMotion {
	page, pageExit := m.pageTransition(dir)
	eyebrow, eyebrowExit := m.eyebrowTransition(dir)
	return pageMotion{page: page.attr(), pageExit: pageExit.exitStyle(), eyebrow: eyebrow.attr(), eyebrowExit: eyebrowExit.exitStyle()}
}

func motionDefaults(reduced bool) motionProfile {
	if reduced {
		softFade := mygoui.Animation{Duration: 100 * time.Millisecond, Ease: mygoui.EaseOut, Oklab: true, NonMotion: true}

		return &motionStyles{
			reduced:       true,
			navSpring:     softFade,
			chipSpring:    softFade,
			pageSpring:    softFade,
			hoverPose:     softFade,
			pressPose:     softFade,
			surfaceColors: colorTransition(softFade),
			hoverColors:   colorTransition(softFade),
			glyphSwap: transitionSpec{
				Duration:     90 * time.Millisecond,
				ExitDuration: 70 * time.Millisecond,
				Ease:         mygoui.EaseOut,
				Enter:        &pose{},
				Exit:         &pose{},
			}.attr(),
			glyphExit: pose{}.exitStyle(),
			notice:    transitionSpec{Duration: -1, ExitDuration: -1},
			overlay: transitionSpec{
				Duration:     110 * time.Millisecond,
				ExitDuration: 90 * time.Millisecond,
				Ease:         mygoui.EaseOut,
				Enter:        &pose{},
				Exit:         &pose{},
			},
			queueDrawer: transitionSpec{
				Duration:     100 * time.Millisecond,
				ExitDuration: 80 * time.Millisecond,
				Ease:         mygoui.EaseOut,
				Enter:        &pose{},
				Exit:         &pose{},
			},
			wallpaperCrossfade: transitionSpec{
				Duration:     140 * time.Millisecond,
				ExitDuration: 140 * time.Millisecond,
				Ease:         mygoui.EaseOut,
				Enter:        &pose{},
				Exit:         &pose{},
			},
		}
	}

	navSpring := mygoui.Animation{
		Spring: mygoui.SpringOptions{Duration: 280 * time.Millisecond, Bounce: 0},
		Oklab:  true,
	}
	chipSpring := mygoui.Animation{
		Spring: mygoui.SpringOptions{Duration: 250 * time.Millisecond, Bounce: 0},
		Oklab:  true,
	}
	pageSpring := mygoui.Animation{
		Spring: mygoui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0},
	}
	hoverPose := mygoui.Animation{
		Spring: mygoui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0},
	}
	pressPose := mygoui.Animation{
		Spring: mygoui.SpringOptions{Duration: 180 * time.Millisecond, Bounce: 0.16},
	}
	nudgePose := mygoui.Animation{
		Spring: mygoui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0.18},
	}
	glyphExit := pose{Scale: 0.72}
	surfaceColor := mygoui.Animation{
		Duration:  260 * time.Millisecond,
		Ease:      mygoui.EaseOut,
		Oklab:     true,
		NonMotion: true,
	}
	hoverColor := mygoui.Animation{
		Duration:  140 * time.Millisecond,
		Ease:      mygoui.EaseOut,
		Oklab:     true,
		NonMotion: true,
	}

	return &motionStyles{
		reduced:         false,
		navSpring:       navSpring,
		chipSpring:      chipSpring,
		pageSpring:      pageSpring,
		hoverPose:       hoverPose,
		pressPose:       pressPose,
		pressTransition: mygoui.Animate(&mygoui.Transition{Pose: true, Animation: pressPose}),
		nudgeTransition: mygoui.Animate(&mygoui.Transition{Pose: true, Animation: nudgePose}),
		surfaceColors:   colorTransition(surfaceColor),
		hoverColors:     colorTransition(hoverColor),
		glyphSwap: transitionSpec{
			Duration:     160 * time.Millisecond,
			ExitDuration: 110 * time.Millisecond,
			Ease:         mygoui.CubicBezier(0.22, 1, 0.36, 1),
			ExitEase:     mygoui.EaseIn,
			Enter:        &pose{Scale: 0.72},
			Exit:         &pose{Scale: 0.72},
		}.attr(),
		glyphExit: glyphExit.exitStyle(),
		notice: transitionSpec{
			Duration:     220 * time.Millisecond,
			ExitDuration: 160 * time.Millisecond,
			Ease:         mygoui.EaseOut,
			ExitEase:     mygoui.EaseIn,
			Enter:        &pose{Y: -8, Collapse: true},
			Exit:         &pose{Y: -8, Collapse: true},
		},
		overlay: transitionSpec{
			Duration:     240 * time.Millisecond,
			Ease:         mygoui.CubicBezier(0.22, 1, 0.36, 1),
			ExitDuration: 170 * time.Millisecond,
			ExitEase:     mygoui.CubicBezier(0.4, 0, 1, 1),
			Enter:        &pose{Y: 26},
			Exit:         &pose{Y: 20},
		},
		queueDrawer: transitionSpec{
			Duration:     200 * time.Millisecond,
			Ease:         mygoui.CubicBezier(0.22, 1, 0.36, 1),
			ExitDuration: 150 * time.Millisecond,
			ExitEase:     mygoui.CubicBezier(0.4, 0, 1, 1),
			Enter:        &pose{X: 28},
			Exit:         &pose{X: 24},
		},
		wallpaperCrossfade: transitionSpec{
			Duration:     380 * time.Millisecond,
			ExitDuration: 380 * time.Millisecond,
			Ease:         mygoui.EaseInOut,
			Enter:        &pose{},
			Exit:         &pose{},
		},
	}
}

func (m *motionStyles) navBgTransition() transitionSpec {
	if m.reduced {
		return transitionSpec{Duration: -1, ExitDuration: -1}
	}
	return transitionSpec{
		Animation: &m.navSpring,
		Match:     navBgMatch{},
	}
}

func (m *motionStyles) navBarTransition() transitionSpec {
	if m.reduced {
		return transitionSpec{Duration: -1, ExitDuration: -1}
	}
	return transitionSpec{
		Animation: &m.navSpring,
		Match:     navBarMatch{},
	}
}

func (m *motionStyles) choiceIndicatorTransition(group string) transitionSpec {
	if m.reduced || group == "" {
		return m.hoverColors
	}
	return transitionSpec{
		Animation: &m.chipSpring,
		Match:     choiceMatch{group: group},
	}
}

func (m *motionStyles) pageTransition(dir float32) (transitionSpec, pose) {
	if m.reduced {
		fade := pose{}
		return transitionSpec{
			Duration:     90 * time.Millisecond,
			ExitDuration: 70 * time.Millisecond,
			Ease:         mygoui.EaseOut,
			Enter:        &fade,
			Exit:         &fade,
		}, fade
	}
	exit := pose{Y: -12 * dir}
	exitCopy := exit
	return transitionSpec{
		Animation:    &m.pageSpring,
		ExitDuration: 160 * time.Millisecond,
		ExitEase:     mygoui.EaseOut,
		Enter:        &pose{Y: 18 * dir},
		Exit:         &exitCopy,
	}, exit
}

func (m *motionStyles) eyebrowTransition(dir float32) (transitionSpec, pose) {
	if m.reduced {
		fade := pose{}
		return transitionSpec{Duration: -1, ExitDuration: -1}, fade
	}
	exit := pose{Y: -5 * dir}
	exitCopy := exit
	return transitionSpec{
		Duration:     200 * time.Millisecond,
		ExitDuration: 130 * time.Millisecond,
		Ease:         mygoui.EaseOut,
		Enter:        &pose{Y: 6 * dir},
		Exit:         &exitCopy,
	}, exit
}

// A profile shares the animation and its enter/exit poses across related controls.
type pose struct {
	X, Y, Scale float32
	Collapse    bool
}

func (p pose) attrs() style.Attr {
	k := p.Scale
	if k == 0 {
		k = 1
	}
	return style.Of(style.X(p.X), style.Y(p.Y), style.Scale(k))
}
func (p pose) exitStyle() style.Attr { return style.Of(p.attrs(), style.Opacity(0)) }

type transitionSpec struct {
	Animation              *mygoui.Animation
	Duration, ExitDuration time.Duration
	Ease, ExitEase         mygoui.Easing
	fixed                  *mygoui.Transition
	Enter, Exit            *pose
	Match                  any
}

func colorTransition(a mygoui.Animation) transitionSpec {
	return transitionSpec{fixed: &mygoui.Transition{Colors: true, Animation: a}}
}

func (t transitionSpec) attr() style.Attr {
	if t.fixed != nil {
		return mygoui.Animate(t.fixed)
	}
	if t.Duration < 0 {
		return style.Of()
	}
	a := mygoui.Animation{Duration: t.Duration, Ease: t.Ease}
	if t.Animation != nil {
		a = *t.Animation
	}
	tr := &mygoui.Transition{Animation: a, Match: t.Match, ExitDuration: t.ExitDuration, ExitEase: t.ExitEase}
	attrs := []style.Attr{mygoui.Animate(tr)}
	if t.Enter != nil {
		attrs = append(attrs, style.Enter(t.Enter.exitStyle()))
	}
	if t.Exit != nil {
		attrs = append(attrs, style.Exit(t.Exit.exitStyle()))
	}
	return style.Of(attrs...)
}

func spinnerRotation() style.Attr {
	if mygoui.Current().WindowHidden().Peek() {
		return style.Of()
	}
	angle := mygoui.NewSignal(float32(0))
	mygoui.OnFrame(func(f mygoui.Frame) bool { angle.Set(float32(f.Now.UnixNano()%900000000) / 2500000); return true })
	return style.Rotate(angle)
}
