package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestModalAnimations(t *testing.T) {
	m, tt, step := mounted(t)
	tracks(t, m, step)
	tt.Frame()

	// Enter: 220ms panel / 180ms backdrop.
	m.Dialog.Set("fields")
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("modal enter did not start animating")
	}
	tt.Advance(100 * time.Millisecond)
	if !tt.Animating() {
		t.Fatal("modal enter settled too early")
	}
	tt.Advance(160 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("modal enter did not settle: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
	}

	// Exit: 120ms panel & backdrop, non-blocking to underlying controls.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if m.Dialog.Peek() != "" {
		t.Fatalf("escape did not close modal: %q", m.Dialog.Peek())
	}
	if !tt.Animating() {
		t.Fatal("modal exit did not start animating")
	}
	tt.Advance(60 * time.Millisecond)
	if !tt.Animating() {
		t.Fatal("modal exit settled too early")
	}
	if err := tt.Click(m.tr("rename")); err != nil {
		t.Fatalf("exiting modal blocked click behind it: %v", err)
	}
	if !m.Rename.Peek() {
		t.Fatal("rename click behind exiting modal did not toggle")
	}
	// Allow both modal exit (120ms) and checkbox color transition (150ms) to settle.
	tt.Advance(200 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("modal exit did not settle: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
	}

	// Direct switch: confirm -> write, plus deny shake while writing.
	m.Dialog.Set("confirm")
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	m.Writing.Set(true)
	m.Dialog.Set("write")
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("modal switch did not animate")
	}
	tt.Advance(300 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("write modal enter did not settle: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
	}

	// Refused Escape and backdrop click keep modal open and trigger 280ms deny shake.
	for _, attempt := range []func(){
		func() { tt.Key(0, ui.KeyEscape) },
		func() { tt.ClickAt(ui.Point{X: 5, Y: 5}) },
	} {
		attempt()
		tt.Frame()
		if m.Dialog.Peek() != "write" {
			t.Fatalf("writing modal was dismissed: %q", m.Dialog.Peek())
		}
		if _, ok := tt.Find(m.tr("writing")); !ok {
			t.Fatal("writing modal content disappeared on refused dismissal")
		}
		if !tt.Animating() {
			t.Fatal("refused dismissal did not trigger deny shake")
		}
		tt.Advance(120 * time.Millisecond)
		if !tt.Animating() {
			t.Fatal("deny shake settled too early")
		}
		tt.Advance(200 * time.Millisecond)
		if tt.Animating() || tt.FrameRequested() {
			t.Fatalf("deny shake did not settle: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
		}
	}

	// Reduce motion settles deny shake immediately.
	tt.SetReduceMotion(true)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if m.Dialog.Peek() != "write" || tt.Animating() {
		t.Fatalf("reduce motion deny shake mismatch: dialog=%q animating=%v", m.Dialog.Peek(), tt.Animating())
	}
	m.Writing.Set(false)
	m.Dialog.Set("")
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
}

func TestToastAnimations(t *testing.T) {
	m, tt, _ := mounted(t)
	tt.Frame()

	// Single toast enter settles cleanly.
	m.Notice.Set(&Toast{Key: "fetched", Detail: "123 · Album · Artist"})
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("toast enter did not start animating")
	}
	tt.Advance(200 * time.Millisecond)
	if !tt.Animating() {
		t.Fatal("toast enter settled too early")
	}
	tt.Advance(250 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("toast enter did not settle: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
	}

	// Second toast stacks and settles cleanly.
	m.Notice.Set(&Toast{Key: "basic", Detail: "456 · Second · Artist"})
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("stacked toast did not start animating")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("stacked toast did not settle: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
	}
	frontCard, ok := tt.Find(m.tr("basic"))
	if !ok {
		t.Fatal("missing front stacked toast")
	}

	// Hovering expands the stack, settles, and pauses auto-dismiss timers.
	tt.MoveTo(ui.Point{X: frontCard.X + 40, Y: frontCard.Y + 4})
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("hovering stacked toasts did not start expand animation")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("expanded stack did not settle: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
	}
	tt.Advance(6 * time.Second)
	if _, ok := tt.Find(m.tr("basic")); !ok {
		t.Fatal("hovered toast expired while pointer rested on stack")
	}

	// Moving pointer away collapses back and resumes timers.
	tt.MoveTo(ui.Point{X: 10, Y: 10})
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("unhovering stack did not start collapse animation")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("collapsed stack did not settle: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
	}

	// Re-emitting an older toast ID deduplicates and animates cleanly.
	m.Notice.Set(&Toast{Key: "fetched", Detail: "123 · Refreshed · Artist"})
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("deduplicated toast promotion did not animate")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("deduplicated toast did not settle: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
	}

	// Dismissing via close button triggers 400ms exit animation and settles.
	if err := tt.Click(m.tr("close")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("toast close did not start exit animation")
	}
	tt.Advance(200 * time.Millisecond)
	if !tt.Animating() {
		t.Fatal("toast exit settled too early")
	}
	tt.Advance(250 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("toast exit did not settle: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
	}

	// Let remaining toast expire via 5s timeout and confirm exit settles cleanly.
	tt.Advance(6 * time.Second)
	tt.Frame()
	tt.Advance(450 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("expired toast did not settle: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
	}
}
