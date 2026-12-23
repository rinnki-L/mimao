package core

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestMotionPresets(t *testing.T) {
	if MotionFast >= MotionBase || MotionBase >= MotionPage || MotionPage >= MotionSlow {
		t.Fatalf("motion durations must increase: %v %v %v %v", MotionFast, MotionBase, MotionPage, MotionSlow)
	}
	pt := PageTransition()
	if pt.Enter == nil || pt.Exit == nil || pt.Duration != MotionPage || pt.AfterExits {
		t.Fatalf("unexpected page transition: %+v", pt)
	}
	// Motion-driven style: incoming content is readable immediately, with no
	// hidden first frame and no delayed introduction.
	if pt.Enter.Opacity != 0 {
		t.Fatalf("page transition must not start from invisible: %+v", pt.Enter)
	}
	row := RowTransition()
	if row.Animation != nil {
		t.Fatalf("row transition must not stagger or delay content: %+v", row)
	}
	if row.Enter != nil && row.Enter.Opacity != 0 {
		t.Fatalf("row transition must not start from invisible: %+v", row.Enter)
	}
	panel := PanelTransition()
	if panel.Enter == nil || panel.Exit == nil || panel.Duration != MotionBase {
		t.Fatalf("unexpected panel transition: %+v", panel)
	}
	if panel.Enter.Opacity != 0 || panel.Enter.Scale != 0 {
		t.Fatalf("panel transition must not hide content behind an intro: %+v", panel.Enter)
	}
	if HoverPose(false, false) != (ui.Pose{}) || HoverPose(true, false) != (ui.Pose{}) || HoverPose(false, true) != (ui.Pose{}) {
		t.Fatalf("controls should stay still under hover/press: %+v %+v %+v", HoverPose(false, false), HoverPose(true, false), HoverPose(false, true))
	}
}

func TestAnimatedValueProgresses(t *testing.T) {
	target := float32(0)
	view := func(c *ui.Context) {
		e := ui.Box(c).Key("motion-box").Size(10, 10)
		v := e.AnimateTo("v", target, ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.Linear})
		ui.Text(c, fmt.Sprintf("%.2f", v))
	}
	tt := ui.NewTester(view, 200, 100)
	tt.Frame()
	if !tt.HasText("0.00") {
		t.Fatalf("initial value missing: %v", tt.Texts())
	}
	target = 1
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	if tt.HasText("0.00") || tt.HasText("1.00") {
		t.Fatalf("value should be mid-animation at 100ms: %v", tt.Texts())
	}
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("1.00") {
		t.Fatalf("value should settle at target: %v", tt.Texts())
	}
}
