package ui

import (
	"time"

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
	surfaceColors      mygoui.ElementTransition
	hoverColors        mygoui.ElementTransition
	glyphSwap          mygoui.ElementTransition
	glyphExit          mygoui.Motion
	repeatSwap         mygoui.ElementTransition
	repeatExit         mygoui.Motion
	notice             mygoui.ElementTransition
	overlay            mygoui.ElementTransition
	queueDrawer        mygoui.ElementTransition
	wallpaperCrossfade mygoui.ElementTransition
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
			surfaceColors: mygoui.ElementTransition{Colors: true, Animation: &softFade},
			hoverColors:   mygoui.ElementTransition{Colors: true, Animation: &softFade},
			glyphSwap: mygoui.ElementTransition{
				Duration:     90 * time.Millisecond,
				ExitDuration: 70 * time.Millisecond,
				Ease:         mygoui.EaseOut,
				Enter:        &mygoui.Motion{},
				Exit:         &mygoui.Motion{},
			},
			repeatSwap: mygoui.ElementTransition{
				Duration:     90 * time.Millisecond,
				ExitDuration: 70 * time.Millisecond,
				Ease:         mygoui.EaseOut,
				Enter:        &mygoui.Motion{},
				Exit:         &mygoui.Motion{},
			},
			notice:        mygoui.ElementTransition{Duration: -1, ExitDuration: -1},
			overlay: mygoui.ElementTransition{
				Duration:     110 * time.Millisecond,
				ExitDuration: 90 * time.Millisecond,
				Ease:         mygoui.EaseOut,
				Enter:        &mygoui.Motion{},
				Exit:         &mygoui.Motion{},
			},
			queueDrawer: mygoui.ElementTransition{
				Duration:     100 * time.Millisecond,
				ExitDuration: 80 * time.Millisecond,
				Ease:         mygoui.EaseOut,
				Enter:        &mygoui.Motion{},
				Exit:         &mygoui.Motion{},
			},
			wallpaperCrossfade: mygoui.ElementTransition{
				Duration:     140 * time.Millisecond,
				ExitDuration: 140 * time.Millisecond,
				Ease:         mygoui.EaseOut,
				Enter:        &mygoui.Motion{},
				Exit:         &mygoui.Motion{},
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
	glyphExit := mygoui.Motion{Scale: 0.72}
	repeatExit := mygoui.Motion{Y: -5}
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
		surfaceColors: mygoui.ElementTransition{Colors: true, Animation: &surfaceColor},
		hoverColors:   mygoui.ElementTransition{Colors: true, Animation: &hoverColor},
		glyphSwap: mygoui.ElementTransition{
			Duration:     160 * time.Millisecond,
			ExitDuration: 110 * time.Millisecond,
			Ease:         mygoui.CubicBezier(0.22, 1, 0.36, 1),
			ExitEase:     mygoui.EaseIn,
			Enter:        &mygoui.Motion{Scale: 0.72},
			Exit:         &mygoui.Motion{Scale: 0.72},
		},
		glyphExit: glyphExit,
		repeatSwap: mygoui.ElementTransition{
			Duration:     170 * time.Millisecond,
			ExitDuration: 110 * time.Millisecond,
			Ease:         mygoui.CubicBezier(0.22, 1, 0.36, 1),
			ExitEase:     mygoui.EaseIn,
			Enter:        &mygoui.Motion{Y: 5},
			Exit:         &mygoui.Motion{Y: -5},
		},
		repeatExit: repeatExit,
		notice: mygoui.ElementTransition{
			Duration:     220 * time.Millisecond,
			ExitDuration: 160 * time.Millisecond,
			Ease:         mygoui.EaseOut,
			ExitEase:     mygoui.EaseIn,
			Enter:        &mygoui.Motion{Y: -8, Collapse: true},
			Exit:         &mygoui.Motion{Y: -8, Collapse: true},
		},
		overlay: mygoui.ElementTransition{
			Duration:     240 * time.Millisecond,
			Ease:         mygoui.CubicBezier(0.22, 1, 0.36, 1),
			ExitDuration: 170 * time.Millisecond,
			ExitEase:     mygoui.CubicBezier(0.4, 0, 1, 1),
			Enter:        &mygoui.Motion{Y: 26},
			Exit:         &mygoui.Motion{Y: 20},
		},
		queueDrawer: mygoui.ElementTransition{
			Duration:     200 * time.Millisecond,
			Ease:         mygoui.CubicBezier(0.22, 1, 0.36, 1),
			ExitDuration: 150 * time.Millisecond,
			ExitEase:     mygoui.CubicBezier(0.4, 0, 1, 1),
			Enter:        &mygoui.Motion{X: 28},
			Exit:         &mygoui.Motion{X: 24},
		},
		wallpaperCrossfade: mygoui.ElementTransition{
			Duration:     380 * time.Millisecond,
			ExitDuration: 380 * time.Millisecond,
			Ease:         mygoui.EaseInOut,
			Enter:        &mygoui.Motion{},
			Exit:         &mygoui.Motion{},
		},
	}
}

func (m motionProfile) navBgTransition() mygoui.ElementTransition {
	if m.reduced {
		return mygoui.ElementTransition{Duration: -1, ExitDuration: -1}
	}
	return mygoui.ElementTransition{
		Animation: &m.navSpring,
		Match:     navBgMatch{},
	}
}

func (m motionProfile) navBarTransition() mygoui.ElementTransition {
	if m.reduced {
		return mygoui.ElementTransition{Duration: -1, ExitDuration: -1}
	}
	return mygoui.ElementTransition{
		Animation: &m.navSpring,
		Match:     navBarMatch{},
	}
}

func (m motionProfile) choiceIndicatorTransition(group string) mygoui.ElementTransition {
	if m.reduced || group == "" {
		return m.hoverColors
	}
	return mygoui.ElementTransition{
		Animation: &m.chipSpring,
		Match:     choiceMatch{group: group},
	}
}

func (m motionProfile) pageTransition(dir float32) (mygoui.ElementTransition, mygoui.Motion) {
	if m.reduced {
		fade := mygoui.Motion{}
		return mygoui.ElementTransition{
			Duration:     90 * time.Millisecond,
			ExitDuration: 70 * time.Millisecond,
			Ease:         mygoui.EaseOut,
			Enter:        &fade,
			Exit:         &fade,
		}, fade
	}
	exit := mygoui.Motion{Y: -12 * dir}
	exitCopy := exit
	return mygoui.ElementTransition{
		Animation:    &m.pageSpring,
		ExitDuration: 160 * time.Millisecond,
		ExitEase:     mygoui.EaseOut,
		Enter:        &mygoui.Motion{Y: 18 * dir},
		Exit:         &exitCopy,
	}, exit
}

func (m motionProfile) eyebrowTransition(dir float32) (mygoui.ElementTransition, mygoui.Motion) {
	if m.reduced {
		fade := mygoui.Motion{}
		return mygoui.ElementTransition{Duration: -1, ExitDuration: -1}, fade
	}
	exit := mygoui.Motion{Y: -5 * dir}
	exitCopy := exit
	return mygoui.ElementTransition{
		Duration:     200 * time.Millisecond,
		ExitDuration: 130 * time.Millisecond,
		Ease:         mygoui.EaseOut,
		Enter:        &mygoui.Motion{Y: 6 * dir},
		Exit:         &exitCopy,
	}, exit
}
