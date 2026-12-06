//go:build guitest

package main

import (
	"image"
	"testing"

	"github.com/ebitenui/ebitenui/widget"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/kazzmir/tracker/xm"
)

// Run with a display, e.g. xvfb-run -a go test -tags guitest ./tracker.
func TestPatternViewFollowsXMRowCount(t *testing.T) {
	module := &xm.XMFile{
		Channels: 2,
		Orders:   []byte{0, 1, 0},
		Patterns: []xm.Pattern{{Rows: 128}, {Rows: 32}},
	}
	player := xm.MakePlayer(module, 48000)
	face, err := loadFont(24)
	if err != nil {
		t.Fatal(err)
	}
	hooks, view := makeChannelView(player, &face)
	player.SetOnChangeOrder(hooks.UpdateOrder)
	view.SetLocation(image.Rect(0, 0, 600, 650))
	view.Render(ebiten.NewImage(600, 650))

	checkRows := func(count int) int {
		t.Helper()
		var scroll float64
		var contentHeight int
		for index, child := range view.Children()[module.Channels+1:] {
			scroller := child.(*widget.ScrollContainer)
			if scroller.ScrollTop != 0 {
				t.Fatal("scroll position was not reset on order change")
			}
			hooks.UpdateRow(count - 1)
			if scroller.ScrollTop <= 0 || scroller.ScrollTop > 1 {
				t.Fatalf("last row %02X did not scroll into view: %v", count-1, scroller.ScrollTop)
			}
			_, height := scroller.PreferredSize()
			if index == 0 {
				scroll, contentHeight = scroller.ScrollTop, height
			} else if scroller.ScrollTop != scroll || height != contentHeight {
				t.Fatal("row labels and channel columns are out of sync")
			}
			hooks.UpdateRow(0)
		}
		return contentHeight
	}

	long := checkRows(128)
	hooks.UpdateRow(127)
	player.NextOrder()
	if short := checkRows(32); short >= long {
		t.Fatalf("shorter pattern height %d did not shrink from %d", short, long)
	}
	player.NextOrder()
	if height := checkRows(128); height != long {
		t.Fatalf("long pattern height after switching back: got %d, want %d", height, long)
	}
}

type patternTestSystem struct{ SystemInterface }

func (patternTestSystem) GetSampleRate() int   { return 48000 }
func (patternTestSystem) GetGlobalVolume() int { return 50 }

func TestPatternViewFillsAvailableHeight(t *testing.T) {
	module := &xm.XMFile{
		Channels: 2,
		Orders:   []byte{0},
		Patterns: []xm.Pattern{{Rows: 128}},
	}
	ui, hooks := makeUI(xm.MakePlayer(module, 48000), patternTestSystem{})
	root := ui.Container
	mainView := root.Children()[len(root.Children())-1].(*widget.Container)
	pattern := mainView.Children()[0].(*widget.Container)
	scrollers := pattern.Children()[module.Channels+1:]
	hooks.UpdateRow(48)

	var top int
	var previousScroll float64
	for _, height := range []int{800, 1000, 500} {
		root.SetLocation(image.Rect(0, 0, 1200, height))
		screen := ebiten.NewImage(1200, height)
		root.Render(screen)
		screen.Deallocate()

		first := scrollers[0].(*widget.ScrollContainer)
		viewport := first.ViewRect()
		if viewport.Max.Y != height || viewport.Dy() <= 0 {
			t.Fatalf("pattern viewport %v does not fill window height %d", viewport, height)
		}
		if top != 0 && (viewport.Min.Y != top || first.ScrollTop == previousScroll) {
			t.Fatalf("viewport or scroll position did not adjust after resize: %v, %v", viewport, first.ScrollTop)
		}
		for _, child := range scrollers[1:] {
			scroller := child.(*widget.ScrollContainer)
			if rect := scroller.ViewRect(); rect.Min.Y != viewport.Min.Y || rect.Max.Y != viewport.Max.Y || scroller.ScrollTop != first.ScrollTop {
				t.Fatal("row numbers and channel columns are out of sync")
			}
		}
		top, previousScroll = viewport.Min.Y, first.ScrollTop
	}
}
