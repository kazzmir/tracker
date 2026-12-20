//go:build !js

package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/kazzmir/tracker/s3m"
)

func testTUI() *trackerTUI {
	file := &s3m.S3MFile{
		Name: "Demo\nSong", Orders: []byte{0, 1},
		ChannelMap: map[int]int{0: 0, 1: 1},
		Patterns: []s3m.Pattern{
			{Rows: [][]s3m.Note{{{ChangeNote: true, Note: 0}}}},
			{Rows: [][]s3m.Note{{{ChangeNote: true, Note: 4}, {ChangeNote: true, Note: 254}}}},
		},
	}
	return newTrackerTUI(s3m.MakePlayer(file, 48000), 48000)
}

func TestTUIShowsPlaybackRowAndSpectrum(t *testing.T) {
	model := testTUI()
	model.player.Update(1.0 / 60)
	model.spectrum.levels[0] = 1
	view := model.View()
	for _, want := range []string{"Song: Demo Song", "Order: 0/2  Pattern: 0  Row: 00", "01: C-1", "02: ...", "█"} {
		if !strings.Contains(view.Content, want) {
			t.Errorf("view missing %q:\n%s", want, view.Content)
		}
	}
	if !view.AltScreen {
		t.Error("expected alternate screen")
	}

	model.Update(tea.WindowSizeMsg{Width: 12, Height: 8})
	lines := strings.Split(model.View().Content, "\n")
	if len(lines) > 8 {
		t.Errorf("view has %d lines, want at most 8", len(lines))
	}
	for _, line := range lines {
		if ansi.StringWidth(line) > 12 {
			t.Errorf("line too wide: %q", line)
		}
	}
}

func TestTUIPlaybackKeys(t *testing.T) {
	model := testTUI()
	press := func(code rune) { model.Update(tea.KeyPressMsg{Code: code}) }
	for range 25 {
		press('-')
	}
	if model.volume != 0 {
		t.Errorf("minimum volume = %d, want 0", model.volume)
	}
	for range 25 {
		press('=')
	}
	if model.volume != 100 {
		t.Errorf("maximum volume = %d, want 100", model.volume)
	}

	press(tea.KeyRight)
	model.player.Update(1.0 / 60)
	if model.order != 1 || model.notes[0] != "E-1" || model.notes[1] != "^^^" {
		t.Fatalf("after right: order %d, notes %v", model.order, model.notes)
	}
	press(tea.KeyLeft)
	if model.order != 0 || model.row != -1 || model.notes[0] != "" {
		t.Fatalf("after left: order %d, row %d, notes %v", model.order, model.row, model.notes)
	}

	press(tea.KeyRight)
	oldPlayer := model.player
	press('r')
	model.player.Update(1.0 / 60)
	if model.player == oldPlayer || model.order != 0 || model.row != 0 || model.notes[0] != "C-1" || model.volume != 100 {
		t.Fatalf("after restart: order %d, row %d, notes %v, volume %d", model.order, model.row, model.notes, model.volume)
	}
}
