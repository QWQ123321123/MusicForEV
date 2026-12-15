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

// motionProfile bundles calibrated transition timings derived from the active reduced-motion state.
type motionProfile struct {
	reduced            bool
	navSpring          mygoui.Animation
	chipSpring         mygoui.Animation
	pageSpring         mygoui.Animation
	hoverPose          mygoui.Animation
	pressPose          mygoui.Animation
	nudgePose          mygoui.Animation
	surfaceColor       mygoui.Animation
	hoverColor         mygoui.Animation
	surfaceColors      transitionSpec
	hoverColors        transitionSpec
	glyphSwap          transitionSpec
	glyphExit          pose
	repeatSwap         transitionSpec
	repeatExit         pose
	notice             transitionSpec
	overlay            transitionSpec
	queueDrawer        transitionSpec
	wallpaperCrossfade transitionSpec
}

func newMotionProfile(reduced bool) motionProfile {
	if reduced {
		softFade := mygoui.Animation{Duration: 100 * time.Millisecond, Ease: mygoui.EaseOut, Oklab: true, NonMotion: true}

		return motionProfile{
			reduced:       true,
			navSpring:     softFade,
			chipSpring:    softFade,
			pageSpring:    softFade,
			hoverPose:     softFade,
			pressPose:     softFade,
			nudgePose:     softFade,
			surfaceColor:  softFade,
			hoverColor:    softFade,
			surfaceColors: transitionSpec{Colors: true, Animation: &softFade},
			hoverColors:   transitionSpec{Colors: true, Animation: &softFade},
			glyphSwap: transitionSpec{
				Duration:     90 * time.Millisecond,
				ExitDuration: 70 * time.Millisecond,
				Ease:         mygoui.EaseOut,
				Enter:        &pose{},
				Exit:         &pose{},
			},
			repeatSwap: transitionSpec{
				Duration:     90 * time.Millisecond,
				ExitDuration: 70 * time.Millisecond,
				Ease:         mygoui.EaseOut,
				Enter:        &pose{},
				Exit:         &pose{},
			},
			notice: transitionSpec{Duration: -1, ExitDuration: -1},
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
	repeatExit := pose{Y: -5}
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

	return motionProfile{
		reduced:       false,
		navSpring:     navSpring,
		chipSpring:    chipSpring,
		pageSpring:    pageSpring,
		hoverPose:     hoverPose,
		pressPose:     pressPose,
		nudgePose:     nudgePose,
		surfaceColor:  surfaceColor,
		hoverColor:    hoverColor,
		surfaceColors: transitionSpec{Colors: true, Animation: &surfaceColor},
		hoverColors:   transitionSpec{Colors: true, Animation: &hoverColor},
		glyphSwap: transitionSpec{
			Duration:     160 * time.Millisecond,
			ExitDuration: 110 * time.Millisecond,
			Ease:         mygoui.CubicBezier(0.22, 1, 0.36, 1),
			ExitEase:     mygoui.EaseIn,
			Enter:        &pose{Scale: 0.72},
			Exit:         &pose{Scale: 0.72},
		},
		glyphExit: glyphExit,
		repeatSwap: transitionSpec{
			Duration:     170 * time.Millisecond,
			ExitDuration: 110 * time.Millisecond,
			Ease:         mygoui.CubicBezier(0.22, 1, 0.36, 1),
			ExitEase:     mygoui.EaseIn,
			Enter:        &pose{Y: 5},
			Exit:         &pose{Y: -5},
		},
		repeatExit: repeatExit,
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

func (m motionProfile) navBgTransition() transitionSpec {
	if m.reduced {
		return transitionSpec{Duration: -1, ExitDuration: -1}
	}
	return transitionSpec{
		Animation: &m.navSpring,
		Match:     navBgMatch{},
	}
}

func (m motionProfile) navBarTransition() transitionSpec {
	if m.reduced {
		return transitionSpec{Duration: -1, ExitDuration: -1}
	}
	return transitionSpec{
		Animation: &m.navSpring,
		Match:     navBarMatch{},
	}
}

func (m motionProfile) choiceIndicatorTransition(group string) transitionSpec {
	if m.reduced || group == "" {
		return m.hoverColors
	}
	return transitionSpec{
		Animation: &m.chipSpring,
		Match:     choiceMatch{group: group},
	}
}

func (m motionProfile) pageTransition(dir float32) (transitionSpec, pose) {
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

func (m motionProfile) eyebrowTransition(dir float32) (transitionSpec, pose) {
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
	Colors                 bool
	Enter, Exit            *pose
	Match                  any
}

func (t transitionSpec) attr() style.Attr {
	if t.Duration < 0 {
		return style.Of()
	}
	a := mygoui.Animation{Duration: t.Duration, Ease: t.Ease}
	if t.Animation != nil {
		a = *t.Animation
	}
	tr := &mygoui.Transition{Animation: a, Colors: t.Colors, Match: t.Match, ExitDuration: t.ExitDuration, ExitEase: t.ExitEase}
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
