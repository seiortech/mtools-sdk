package components

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestHistoryPanelEmpty(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		HistoryPanel(c, HistoryPanelProps{
			Title: "Test History",
			Count: 0,
			Items: nil,
		})
	}, 320, 500)

	tt.Frame()

	if !tt.HasText("Test History") {
		t.Fatalf("expected title 'Test History'")
	}
	if !tt.HasText("No history yet") {
		t.Fatalf("expected empty state text 'No history yet'")
	}
	if !tt.HasText("0") {
		t.Fatalf("expected count badge '0'")
	}
}

func TestHistoryPanelWithItemsAndActions(t *testing.T) {
	cleared := false
	deletedID := ""
	shownPath := ""

	items := []HistoryCardItem{
		{
			ID:       "item_1",
			Title:    "First Video",
			Subtitle: "Channel A · 05:00",
			FilePath: "/path/video1.mp4",
		},
	}

	tt := ui.NewTester(func(c *ui.Context) {
		HistoryPanel(c, HistoryPanelProps{
			Title: "Download History",
			Count: len(items),
			Items: items,
			OnClearAll: func() {
				cleared = true
			},
			OnDelete: func(id string) {
				deletedID = id
			},
			OnShow: func(p string) {
				shownPath = p
			},
		})
	}, 320, 500)

	tt.Frame()

	if !tt.HasText("Download History") {
		t.Fatalf("expected 'Download History'")
	}
	if !tt.HasText("First Video") {
		t.Fatalf("expected item title 'First Video'")
	}
	if !tt.HasText("Channel A · 05:00") {
		t.Fatalf("expected item subtitle")
	}

	// Click Show
	if err := tt.Click("Show"); err != nil {
		t.Fatalf("Click 'Show' failed: %v", err)
	}
	if shownPath != "/path/video1.mp4" {
		t.Fatalf("expected shownPath '/path/video1.mp4', got %q", shownPath)
	}

	// Click Delete
	if err := tt.Click("✕"); err != nil {
		t.Fatalf("Click '✕' failed: %v", err)
	}
	if deletedID != "item_1" {
		t.Fatalf("expected deletedID 'item_1', got %q", deletedID)
	}

	// Click Clear All
	if err := tt.Click("Clear All"); err != nil {
		t.Fatalf("Click 'Clear All' failed: %v", err)
	}
	if !cleared {
		t.Fatalf("expected cleared == true")
	}
}

func TestHistoryPanelToast(t *testing.T) {
	dismissed := false

	tt := ui.NewTester(func(c *ui.Context) {
		HistoryPanel(c, HistoryPanelProps{
			Title:        "History",
			ToastMessage: "File was moved or deleted",
			OnDismissToast: func() {
				dismissed = true
			},
		})
	}, 320, 500)

	tt.Frame()

	if !tt.HasText("File was moved or deleted") {
		t.Fatalf("expected toast text")
	}

	if err := tt.Click("✕"); err != nil {
		t.Fatalf("Click toast '✕' failed: %v", err)
	}
	if !dismissed {
		t.Fatalf("expected toast dismiss callback called")
	}
}

func TestHistoryPanelHeaderButtonsAndShowHide(t *testing.T) {
	customClicked := false

	tt := ui.NewTester(func(c *ui.Context) {
		HistoryPanel(c, HistoryPanelProps{
			Title:    "Download History",
			Count:    1,
			ShowHide: false,
			Items: []HistoryCardItem{
				{ID: "1", Title: "Clip", FilePath: "/tmp/clip.mp4"},
			},
			HeaderButtons: []HistoryHeaderButton{
				{
					ID:    "open_folder",
					Label: "Open Folder",
					OnClick: func() {
						customClicked = true
					},
				},
			},
			OnHide: func() {},
		})
	}, 320, 500)

	tt.Frame()

	if tt.HasText("Hide »") {
		t.Fatalf("expected 'Hide »' button to be hidden when ShowHide is false")
	}
	if !tt.HasText("Open Folder") {
		t.Fatalf("expected custom header button 'Open Folder'")
	}
	if err := tt.Click("Open Folder"); err != nil {
		t.Fatalf("Click 'Open Folder' failed: %v", err)
	}
	if !customClicked {
		t.Fatalf("expected customClicked == true")
	}
}

func TestHistoryPanelVirtualizedListAndLabels(t *testing.T) {
	var listState ui.ListState
	deletedID := ""
	dismissed := false

	items := []HistoryCardItem{
		{Key: "k1", ID: "1", Title: "Alpha", FilePath: "/tmp/a"},
		{Key: "k2", ID: "2", Title: "Beta", FilePath: "/tmp/b"},
	}

	tt := ui.NewTester(func(c *ui.Context) {
		HistoryPanel(c, HistoryPanelProps{
			Title:             "History",
			Count:             len(items),
			Items:             items,
			ListState:         &listState,
			ToastMessage:      "Missing file",
			DeleteLabel:       "Delete item",
			DismissToastLabel: "Close toast",
			OnDismissToast:    func() { dismissed = true },
			OnDelete:          func(id string) { deletedID = id },
		})
	}, 320, 500)

	tt.Frame()
	if !tt.HasText("Alpha") || !tt.HasText("Beta") {
		t.Fatalf("expected virtualized items Alpha and Beta")
	}
	if err := tt.Click("Close toast"); err != nil {
		t.Fatalf("Click 'Close toast' failed: %v", err)
	}
	if !dismissed {
		t.Fatalf("expected toast dismiss callback called via accessible label")
	}
	if err := tt.Click("Delete item"); err != nil {
		t.Fatalf("Click 'Delete item' failed: %v", err)
	}
	if deletedID == "" {
		t.Fatalf("expected delete callback called via accessible label")
	}
}
