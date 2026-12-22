package kit_test

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/kit"
	"am-tagger/internal/ui/lucide"
)

func mount(t *testing.T, view func()) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func() {
		ctx := ui.Current()
		ctx.SetTheme(kit.Theme(false, ""))
		view()
	}, 960, 640)
	t.Cleanup(func() {
		defer tt.Close()
		tt.Frame()
		if len(tt.Untracked())+len(tt.StaticEffects())+len(tt.OwnedWrites())+len(tt.StoreWrites()) > 0 {
			t.Errorf("untracked %v static %v owned %v store %v", tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites(), tt.StoreWrites())
		}
	})
	return tt
}

func TestButtonGroupAndInput(t *testing.T) {
	query := ui.NewSignal("")
	loading := ui.NewSignal(false)
	var submitted, primaryClicks, groupA, groupB int

	tt := mount(t, func() {
		ui.Row().Style(kit.Row, s.Width(s.Fill), s.Padding(16)).Children(func() {
			kit.Input(query, kit.InputProps{
				Large:       true,
				Prefix:      lucide.Link2(),
				Placeholder: "Album URL",
				Label:       "Album URL",
				OnSubmit:    func() { submitted++ },
			}).Style(kit.Grow)
			kit.LoadingButton("Fetch", "Fetching", lucide.CloudDownload(), loading.Get, func() { primaryClicks++ }).
				Style(kit.LargeButton).
				Disabled(loading.Get)
			kit.ButtonGroup(true,
				kit.GroupItem("Save", lucide.Save(), func() { groupA++ }),
				kit.GroupIcon("Fields", lucide.Tags(), func() { groupB++ }),
			)
		})
	})

	if err := tt.Focus("Album URL"); err != nil {
		t.Fatal(err)
	}
	tt.Type("https://music.apple.com/us/album/1")
	tt.Key(0, ui.KeyEnter)
	if submitted != 1 || query.Peek() != "https://music.apple.com/us/album/1" {
		t.Fatalf("input submit failed: submitted=%d value=%q", submitted, query.Peek())
	}

	if err := tt.Click("Fetch"); err != nil {
		t.Fatal(err)
	}
	if primaryClicks != 1 {
		t.Fatalf("expected 1 click on Fetch, got %d", primaryClicks)
	}

	loading.Set(true)
	tt.Frame()
	if _, ok := tt.Find("Fetching"); !ok {
		t.Fatal("loading label not shown")
	}
	loading.Set(false)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("button did not settle after loading ended: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
	}

	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Fields"); err != nil {
		t.Fatal(err)
	}
	if groupA != 1 || groupB != 1 {
		t.Fatalf("button group clicks mismatch: a=%d b=%d", groupA, groupB)
	}
}

func TestModalHostCanCloseAndToastController(t *testing.T) {
	active := ui.NewSignal("")
	locked := ui.NewSignal(true)
	var toasts *kit.ToastController

	tt := mount(t, func() {
		ctx := ui.Current()
		toasts = kit.MountToastHost(ctx, func() string { return "Dismiss" })
		kit.ModalHost(active, kit.ModalSpec{
			Kind:     "busy",
			CanClose: func() bool { return !locked.Peek() },
			Body: func(closeDialog func()) {
				kit.ModalHeader(lucide.Save(), "Busy", "Close", closeDialog, nil)
			},
		})
	})

	active.Set("busy")
	tt.Frame()
	tt.Advance(300 * time.Millisecond)

	// Programmatic dismissal while locked is refused and triggers deny shake.
	active.Set("")
	tt.Frame()
	if active.Peek() != "busy" {
		t.Fatalf("locked modal closed programmatically: %q", active.Peek())
	}
	if !tt.Animating() {
		t.Fatal("refused dismissal did not animate deny shake")
	}
	tt.Advance(320 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("deny shake did not settle: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
	}

	// Unlock and dismiss cleanly.
	locked.Set(false)
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if active.Peek() != "" {
		t.Fatalf("unlocked modal did not close: %q", active.Peek())
	}
	tt.Advance(200 * time.Millisecond)

	// Standalone toast push + dismiss without any domain Model.
	toasts.Push(kit.ToastItem{ID: "saved", Title: "Saved", Detail: "3 tracks updated"})
	tt.Frame()
	tt.Advance(450 * time.Millisecond)
	if _, ok := tt.Find("Saved"); !ok {
		t.Fatal("toast title not rendered")
	}
	if err := tt.Click("Dismiss"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(450 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("toast close did not settle: animating=%v frame=%v", tt.Animating(), tt.FrameRequested())
	}
}

func TestGenericSelectSegmentedAndCheckbox(t *testing.T) {
	precision := ui.NewSignal(2)
	theme := ui.NewSignal("system")
	tri := ui.NewSignal(ui.CheckMixed)
	var precisionChanges, themeChanges int

	tt := mount(t, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
			kit.Select(precision, []int{2, 3}, func(v int) string {
				if v == 3 {
					return "00:00.000"
				}
				return "00:00.00"
			}).OnChange(func() { precisionChanges++ })
			kit.Segmented(theme, false, []string{"system", "light", "dark"}, nil).OnChange(func() { themeChanges++ })
			kit.TriCheckbox(tri, "Select All")
		})
	})

	if err := tt.Click("00:00.00"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("00:00.000"); err != nil {
		t.Fatal(err)
	}
	if precision.Peek() != 3 || precisionChanges != 1 {
		t.Fatalf("generic Select[int] mismatch: value=%d changes=%d", precision.Peek(), precisionChanges)
	}

	if err := tt.Click("dark"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	if theme.Peek() != "dark" || themeChanges != 1 {
		t.Fatalf("generic Segmented[string] mismatch: value=%q changes=%d", theme.Peek(), themeChanges)
	}

	if err := tt.Click("Select All"); err != nil {
		t.Fatal(err)
	}
	if tri.Peek() != ui.CheckOn {
		t.Fatalf("TriCheckbox did not transition from mixed to on: %v", tri.Peek())
	}
}
