package widget

import (
	"image/color"
	"testing"
)

func TestListEntryTextColor(t *testing.T) {
	green := color.NRGBA{R: 75, G: 220, B: 100, A: 255}
	list := newList(t,
		ListOpts.Entries([]any{"self", "other"}),
		ListOpts.EntryLabelFunc(func(entry any) string { return entry.(string) }),
		ListOpts.EntryTextColorFunc(func(entry any) color.Color {
			if entry == "self" {
				return green
			}
			return nil
		}),
	)
	check := func() {
		t.Helper()
		self := listEntryButtons(list)[0].computedParams.TextColor
		if self.Idle != green || self.Hover != green || self.Pressed != green || self.Disabled != green {
			t.Fatal("self entry did not retain green text in all states")
		}
		if listEntryButtons(list)[1].computedParams.TextColor.Idle != color.Transparent {
			t.Fatal("other entry did not retain its default text color")
		}
	}
	check()
	list.SetSelectedEntry("self")
	check()
	list.SetSelectedEntry("other")
	check()
	list.UpdateEntry("self")
	check()
	list.SetEntries([]any{"self", "other"})
	check()
}
