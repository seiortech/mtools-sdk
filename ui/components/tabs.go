package components

import (
	"github.com/egoist/mygo/ui"

	"github.com/seiortech/mtools-sdk/ui/theme"
)

// Tabs renders Bauhaus block tabs using ui.TabsBase with Sage Garden styling.
func Tabs(c *ui.Context, key string, selected *int, labels ...string) {
	TabsWithChange(c, key, selected, nil, labels...)
}

// TabsWithChange renders Bauhaus block tabs using ui.TabsBase and runs onChange
// when the user selects a different tab (after MyGo applies the bound index).
func TabsWithChange(c *ui.Context, key string, selected *int, onChange func(), labels ...string) {
	if c == nil {
		return
	}
	if selected == nil {
		var zero int
		selected = &zero
	}
	tabs := ui.TabsBase(c.Key(key), selected, len(labels))
	if onChange != nil {
		tabs.List.OnChange(onChange)
	}

	tabs.List.Wrap().Gap(0).Border(2, theme.Ink).Children(func() {
		for i, label := range labels {
			tab := tabs.Tab(i).Padding(8, 16).Radius(0)
			if i == *selected {
				tab.Background(theme.Accent).
					TextColor(theme.OnField).
					BorderWidth(0, 0, 4, 0).BorderColor(theme.Ink)
			} else {
				tab.Background(theme.Paper).TextColor(theme.Ink)
			}
			tab.Children(func() {
				ui.Text(c, label).FontSize(14).FontWeight(600).SingleLine()
			})
		}
	})
}
