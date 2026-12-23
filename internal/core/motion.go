package core

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Motion tokens: the single source of truth for how mimao moves.
// All UI code should take durations, curves and transitions from here
// instead of inventing its own timing.
const (
	MotionFast = 120 * time.Millisecond // hover / press / small color shifts
	MotionBase = 200 * time.Millisecond // controls, confirm bars, drawers
	MotionPage = 260 * time.Millisecond // top-level page & section swaps
	MotionSlow = 420 * time.Millisecond // hero / layout morphs

	MotionStaggerStep = 22 * time.Millisecond
	MotionStaggerMax  = 12
)

var (
	CurveEnter    = ui.EaseOut
	CurveExit     = ui.EaseIn
	CurveStandard = ui.EaseInOut
)

// Stagger returns the entry delay of the i-th item in a list.
func Stagger(i int) time.Duration {
	if i < 0 {
		i = 0
	}
	if i > MotionStaggerMax {
		i = MotionStaggerMax
	}
	return time.Duration(i) * MotionStaggerStep
}

// PageTransition swaps whole pages/sections: the new page rises and fades in
// on a soft spring, the old one fades out quickly, and the two never overlap
// in flow (AfterExits).
func PageTransition() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     MotionPage,
		Ease:         CurveStandard,
		Animation:    &ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.08}},
		ExitDuration: 140 * time.Millisecond,
		ExitEase:     CurveExit,
		Enter:        &ui.Motion{Y: 14, Opacity: 0},
		Exit:         &ui.Motion{Opacity: 0},
	}
}

// PanelTransition is for confirm bars, dialogs, popovers and floating cards.
func PanelTransition() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     MotionBase,
		Ease:         CurveEnter,
		Animation:    &ui.Animation{Spring: ui.SpringOptions{Duration: 380 * time.Millisecond, Bounce: 0.18}},
		ExitDuration: MotionFast,
		ExitEase:     CurveExit,
		Enter:        &ui.Motion{Y: 10, Scale: 0.97, Opacity: 0},
		Exit:         &ui.Motion{Y: 6, Scale: 0.98, Opacity: 0},
	}
}

// DrawerTransition slides a side panel in from the trailing edge.
func DrawerTransition() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     MotionPage,
		Ease:         CurveEnter,
		Animation:    &ui.Animation{Spring: ui.SpringOptions{Duration: 340 * time.Millisecond, Bounce: 0.06}},
		ExitDuration: 160 * time.Millisecond,
		ExitEase:     CurveExit,
		Enter:        &ui.Motion{X: 28, Opacity: 0},
		Exit:         &ui.Motion{X: 20, Opacity: 0},
	}
}

// RowTransition staggers list rows as they enter and exit.
func RowTransition(i int) ui.ElementTransition {
	return ui.ElementTransition{
		Animation: &ui.Animation{
			Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.1},
			Delay:  Stagger(i),
		},
		ExitDuration: MotionFast,
		ExitEase:     CurveExit,
		ExitDelay:    -1,
		Enter:        &ui.Motion{Y: 10, Opacity: 0},
		Exit:         &ui.Motion{Opacity: 0},
	}
}

// HoverPose is the pose of an interactive card, row or button.
func HoverPose(hovered, pressed bool) ui.Pose {
	switch {
	case pressed:
		return ui.Pose{Y: 0, Scale: 0.985}
	case hovered:
		return ui.Pose{Y: -2, Scale: 1.012}
	default:
		return ui.Pose{}
	}
}

// ApplyInteraction animates hover/press feedback on an element.
func ApplyInteraction(e ui.Element, hovered, pressed bool) ui.Element {
	return e.AnimatePose(HoverPose(hovered, pressed), ui.Snappy)
}

// PulseOpacity makes an element breathe between low and high opacity, for
// loading placeholders and busy indicators. It keeps asking for frames while
// built, so only use it on small transient elements.
func PulseOpacity(e ui.Element, key any, low, high float32) ui.Element {
	if high < low {
		low, high = high, low
	}
	t := e.Loop(key, 1200*time.Millisecond, ui.Bounce(ui.EaseInOut))
	return e.Opacity(low + (high-low)*t)
}

// Spin returns a 0..360 angle for a spinner built with e.Loop.
func Spin(e ui.Element, key any) float32 {
	return e.Loop(key, 900*time.Millisecond, ui.Linear) * 360
}

// AnimatedColor transitions a color with the standard motion curve.
func AnimatedColor(e ui.Element, key any, target ui.Color) ui.Color {
	return e.AnimateColor(key, target, ui.Animation{Duration: MotionBase, Ease: CurveStandard, Oklab: true})
}

// AnimatedValue transitions a numeric value (progress, width, opacity) with
// the standard motion curve.
func AnimatedValue(e ui.Element, key any, target float32) float32 {
	return e.AnimateTo(key, target, ui.Animation{Duration: MotionBase, Ease: CurveStandard})
}
