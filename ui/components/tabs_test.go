package components

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTabsWithChangeCommitsOnClickAndKeys(t *testing.T) {
	selected := 0
	committed := 0
	changes := 0

	tt := ui.NewTester(func(c *ui.Context) {
		idx := committed
		TabsWithChange(c, "test-tabs", &idx, func() {
			committed = idx
			changes++
		}, "General", "Advanced", "About")
		selected = committed
	}, 800, 400)
	tt.Frame()

	if err := tt.Click("Advanced"); err != nil {
		t.Fatalf("click Advanced: %v", err)
	}
	if selected != 1 || committed != 1 || changes != 1 {
		t.Fatalf("expected tab 1 committed after click, got selected=%d committed=%d changes=%d", selected, committed, changes)
	}

	tt.Key(0, ui.KeyRight)
	if selected != 2 || committed != 2 || changes != 2 {
		t.Fatalf("expected tab 2 committed after arrow right, got selected=%d committed=%d changes=%d", selected, committed, changes)
	}
}

func TestTabsWithChangeNilContext(t *testing.T) {
	TabsWithChange(nil, "k", nil, nil, "A", "B")
}
