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
	reduced       bool
	navSpring     mygoui.Animation
	chipSpring    mygoui.Animation
	pageSpring    mygoui.Animation
	overlaySpring mygoui.Animation
	vinylSpring   mygoui.Animation
	hoverPose     mygoui.Animation
	surfaceColor  mygoui.Animation
	hoverColor    mygoui.Animation
	surfaceColors mygoui.ElementTransition
	hoverColors   mygoui.ElementTransition
	notice             mygoui.ElementTransition
	overlay            mygoui.ElementTransition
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
			overlaySpring: softFade,
			vinylSpring:   softFade,
			hoverPose:     softFade,
			surfaceColor:  softFade,
			hoverColor:    softFade,
			surfaceColors: mygoui.ElementTransition{Colors: true, Animation: &softFade},
			hoverColors:   mygoui.ElementTransition{Colors: true, Animation: &softFade},
			notice:        mygoui.ElementTransition{Duration: -1, ExitDuration: -1},
			overlay: mygoui.ElementTransition{
				Duration:     110 * time.Millisecond,
				ExitDuration: 90 * time.Millisecond,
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
	overlaySpring := mygoui.Animation{
		Spring: mygoui.SpringOptions{Duration: 380 * time.Millisecond, Bounce: 0},
	}
	vinylSpring := mygoui.Animation{
		Spring: mygoui.SpringOptions{Duration: 420 * time.Millisecond, Bounce: 0},
		Delay:  35 * time.Millisecond,
	}
	hoverPose := mygoui.Animation{
		Spring: mygoui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0},
	}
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
		overlaySpring: overlaySpring,
		vinylSpring:   vinylSpring,
		hoverPose:     hoverPose,
		surfaceColor:  surfaceColor,
		hoverColor:    hoverColor,
		surfaceColors: mygoui.ElementTransition{Colors: true, Animation: &surfaceColor},
		hoverColors:   mygoui.ElementTransition{Colors: true, Animation: &hoverColor},
		notice: mygoui.ElementTransition{
			Duration:     220 * time.Millisecond,
			ExitDuration: 160 * time.Millisecond,
			Ease:         mygoui.EaseOut,
			ExitEase:     mygoui.EaseIn,
			Enter:        &mygoui.Motion{Y: -8, Collapse: true},
			Exit:         &mygoui.Motion{Y: -8, Collapse: true},
		},
		overlay: mygoui.ElementTransition{
			Animation:    &overlaySpring,
			ExitDuration: 220 * time.Millisecond,
			ExitEase:     mygoui.EaseOut,
			Enter:        &mygoui.Motion{Y: 42, Scale: 0.985},
			Exit:         &mygoui.Motion{Y: 32, Scale: 0.99},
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
