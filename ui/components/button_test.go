package components

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCircularButtonClick(t *testing.T) {
	clicked := false
	tt := ui.NewTester(func(c *ui.Context) {
		CircularButton(c, "Browse", func() {
			clicked = true
		})
	}, 200, 200)

	tt.Frame()
	if err := tt.Click("Browse"); err != nil {
		t.Fatalf("Click failed: %v", err)
	}
	tt.Frame()

	if !clicked {
		t.Fatalf("expected click handler to be invoked")
	}
}

func TestPrimaryButtonClick(t *testing.T) {
	clicked := false
	tt := ui.NewTester(func(c *ui.Context) {
		PrimaryButton(c, "Action", func() {
			clicked = true
		})
	}, 200, 200)

	tt.Frame()
	if err := tt.Click("Action"); err != nil {
		t.Fatalf("Click failed: %v", err)
	}
	tt.Frame()

	if !clicked {
		t.Fatalf("expected click handler to be invoked")
	}
}

func TestSecondaryButtonClick(t *testing.T) {
	clicked := false
	tt := ui.NewTester(func(c *ui.Context) {
		SecondaryButton(c, "Cancel", func() {
			clicked = true
		})
	}, 200, 200)

	tt.Frame()
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("Click failed: %v", err)
	}
	tt.Frame()

	if !clicked {
		t.Fatalf("expected click handler to be invoked")
	}
}

func TestBackButtonClick(t *testing.T) {
	clicked := false
	tt := ui.NewTester(func(c *ui.Context) {
		BackButton(c, func() {
			clicked = true
		})
	}, 200, 200)

	tt.Frame()
	if err := tt.Click("← Back"); err != nil {
		t.Fatalf("Click failed: %v", err)
	}
	tt.Frame()

	if !clicked {
		t.Fatalf("expected click handler to be invoked")
	}
}

func TestButtonsAndControlsHeightAlignment(t *testing.T) {
	val := "test value"
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			Field(c, FieldProps{
				Label: "Input Label",
				Value: &val,
			})
			PrimaryButton(c, "Primary Action", func() {})
			SecondaryButton(c, "Secondary Action", func() {})
		})
	}, 600, 200)

	tt.Frame()

	pri, okPri := tt.Access("Primary Action")
	if !okPri {
		t.Fatalf("Primary Action not found in access tree")
	}
	sec, okSec := tt.Access("Secondary Action")
	if !okSec {
		t.Fatalf("Secondary Action not found in access tree")
	}

	if pri.Bounds.H != 36 {
		t.Errorf("expected PrimaryButton height 36 DIP, got %f", pri.Bounds.H)
	}
	if sec.Bounds.H != 36 {
		t.Errorf("expected SecondaryButton height 36 DIP, got %f", sec.Bounds.H)
	}
}

func TestDangerButtonClickAndDisabled(t *testing.T) {
	clicked := false
	disabled := false
	tt := ui.NewTester(func(c *ui.Context) {
		DangerButton(c, "Delete", func() {
			clicked = true
		}).Disabled(disabled)
	}, 200, 200)

	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("Click failed: %v", err)
	}
	tt.Frame()
	if !clicked {
		t.Fatalf("expected DangerButton click handler to be invoked")
	}

	clicked = false
	disabled = true
	tt.Frame()
	_ = tt.Click("Delete")
	tt.Frame()
	if clicked {
		t.Fatalf("expected disabled DangerButton not to invoke click handler")
	}
}

func TestLogoDefaultRadiusSquare(t *testing.T) {
	cfg := DefaultLogoConfig()
	if cfg.Radius != [4]float32{0, 0, 0, 0} {
		t.Fatalf("expected square corners [0,0,0,0], got %v", cfg.Radius)
	}
}
