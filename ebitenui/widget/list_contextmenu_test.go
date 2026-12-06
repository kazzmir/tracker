package widget

import (
	"image"
	"testing"

	"github.com/ebitenui/ebitenui/event"
)

func TestListEntryContextMenu(t *testing.T) {
	menu := NewContainer()
	list := newList(t,
		ListOpts.Entries([]any{"self", "other"}),
		ListOpts.EntryLabelFunc(func(entry any) string { return entry.(string) }),
		ListOpts.EntryContextMenuFunc(func(entry any) *Container {
			if entry == "other" {
				return menu
			}
			return nil
		}),
	)
	buttons := listEntryButtons(list)
	if buttons[0].GetWidget().ContextMenu != nil || buttons[1].GetWidget().ContextMenu != menu {
		t.Fatal("entry context menus not attached to their corresponding rows")
	}
	fired := false
	buttons[1].GetWidget().ContextMenuEvent.AddHandler(func(args any) {
		if args.(*WidgetContextMenuEventArgs).Widget.ContextMenu == menu {
			fired = true
		}
	})
	buttons[1].GetWidget().FireContextMenuEvent(nil, image.Pt(20, 30))
	event.ExecuteDeferred()
	if !fired {
		t.Fatal("row did not emit a context menu event")
	}
	list.SetEntries([]any{"other", "self"})
	if listEntryButtons(list)[0].GetWidget().ContextMenu != menu {
		t.Fatal("rebuilt row lost context menu")
	}
}
