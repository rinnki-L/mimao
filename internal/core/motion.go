package core

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Motion tokens: the single source of truth for how mimao moves, following
// the "动效驱动 / Motion-Driven" UI style in the user's UI风格图鉴:
//
//   - Motion exists to explain structure, progress and state transitions.
//   - Core state stays readable at once; nothing waits on an animation.
//   - Prefer transform and opacity; keep motion short and interruptible.
//   - Never use persistent motion, forced intros or scroll hijacking, and
//     never let animation be the only feedback.
//
// All UI code should take durations, curves and transitions from here
// instead of inventing its own timing.
const (
	MotionFast = 90 * time.Millisecond  // hover / press / small color shifts
	MotionBase = 150 * time.Millisecond // controls, confirm bars, popovers
	MotionPage = 200 * time.Millisecond // top-level page & section swaps
	MotionSlow = 300 * time.Millisecond // layout moves / emphasis
)

var (
	CurveEnter    = ui.EaseOut
	CurveExit     = ui.EaseIn
	CurveStandard = ui.EaseInOut
)

// PageTransition swaps whole pages/sections. The incoming page is readable
// from its first frame (it only shifts a few DIPs, never starts invisible) so
// navigation never forces the user to wait for an intro.
func PageTransition() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     MotionPage,
		Ease:         CurveEnter,
		ExitDuration: MotionFast,
		ExitEase:     CurveExit,
		Enter:        &ui.Motion{Y: 6},
		Exit:         &ui.Motion{Opacity: 0},
	}
}

// PanelTransition is for confirm bars, dialogs, popovers and inline state
// cards. It only shifts a few DIPs to show where the panel comes from; the
// panel is readable from the first frame, so buttons and error text are never
// hidden behind an intro.
func PanelTransition() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     MotionBase,
		Ease:         CurveEnter,
		ExitDuration: MotionFast,
		ExitEase:     CurveExit,
		Enter:        &ui.Motion{Y: 6},
		Exit:         &ui.Motion{Opacity: 0},
	}
}

// DrawerTransition slides a side panel in from the trailing edge.
func DrawerTransition() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     MotionPage,
		Ease:         CurveEnter,
		ExitDuration: MotionFast,
		ExitEase:     CurveExit,
		Enter:        &ui.Motion{X: 16},
		Exit:         &ui.Motion{X: 12, Opacity: 0},
	}
}

// RowTransition explains a row appearing or moving in a list. There is no
// staggered intro delay: rows are readable immediately and keep their layout
// stable while they move.
func RowTransition() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     MotionBase,
		Ease:         CurveEnter,
		ExitDuration: MotionFast,
		ExitEase:     CurveExit,
		Enter:        &ui.Motion{Y: 4},
		Exit:         &ui.Motion{Opacity: 0},
	}
}

// HoverPose is the pose of an interactive card, row or button. The
// motion-driven style keeps controls still under the pointer: hover and press
// are answered by the control's own immediate styling, not by decorative
// movement.
func HoverPose(hovered, pressed bool) ui.Pose {
	return ui.Pose{}
}

// ApplyInteraction leaves an element in place. It stays as the single hook for
// interaction feedback so the style decision lives in one place; spatial
// hover/press motion is intentionally not used.
func ApplyInteraction(e ui.Element, hovered, pressed bool) ui.Element {
	return e
}

// PulseOpacity breathes a small loading indicator while work is in progress.
// Loading text stays readable; only use this on transient busy elements.
func PulseOpacity(e ui.Element, key any, low, high float32) ui.Element {
	if high < low {
		low, high = high, low
	}
	// Keep busy text legible through the pulse; the label is the primary
	// progress feedback and the fade is only a supporting cue.
	if low < 0.65 {
		low = 0.65
	}
	t := e.Loop(key, 1200*time.Millisecond, ui.Bounce(ui.EaseInOut))
	return e.Opacity(low + (high-low)*t)
}

// Spin returns a 0..360 angle for a transient loading indicator.
func Spin(e ui.Element, key any) float32 {
	return e.Loop(key, 900*time.Millisecond, ui.Linear) * 360
}

// AnimatedColor explains a state change (selection, active row) by
// interpolating the color briefly.
func AnimatedColor(e ui.Element, key any, target ui.Color) ui.Color {
	return e.AnimateColor(key, target, ui.Animation{Duration: MotionBase, Ease: CurveEnter, Oklab: true})
}

// AnimatedValue explains progress changes (progress bar, volume) by moving
// the value briefly instead of snapping or looping.
func AnimatedValue(e ui.Element, key any, target float32) float32 {
	return e.AnimateTo(key, target, ui.Animation{Duration: MotionBase, Ease: CurveEnter})
}
