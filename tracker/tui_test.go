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
	first := make([][]s3m.Note, 64)
	first[0] = []s3m.Note{{ChangeNote: true, Note: 0}}
	first[1] = []s3m.Note{{}, {ChangeNote: true, Note: 7}}
	second := make([][]s3m.Note, 64)
	second[0] = []s3m.Note{{ChangeNote: true, Note: 4}, {ChangeNote: true, Note: 254}}
	file := &s3m.S3MFile{
		Name: "Demo\nSong", Orders: []byte{0, 1},
		ChannelMap: map[int]int{0: 0, 1: 1},
		Patterns:   []s3m.Pattern{{Rows: first}, {Rows: second}},
	}
	return newTrackerTUI(s3m.MakePlayer(file, 48000), 48000)
}

func TestTUIShowsPlaybackRowAndSpectrum(t *testing.T) {
	model := testTUI()
	model.player.Update(1.0 / 60)
	model.spectrum.levels[0] = 1
	view := model.View()
	for _, want := range []string{"Song: Demo Song", "Order: 0/2  Pattern: 0  Row: 00", ">000 C-1 ...", " 001 ... G-1"} {
		if !strings.Contains(ansi.Strip(view.Content), want) {
			t.Errorf("view missing %q:\n%s", want, view.Content)
		}
	}
	for _, want := range []string{"\x1b[36m█", "\x1b[32m G-1", "\x1b[7m>000"} {
		if !strings.Contains(view.Content, want) {
			t.Errorf("view missing styled text %q", want)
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
	if model.order != 1 || !strings.Contains(model.View().Content, ">000 E-1 ^^^") {
		t.Fatalf("after right:\n%s", model.View().Content)
	}
	press(tea.KeyLeft)
	if model.order != 0 || model.row != -1 || !strings.Contains(ansi.Strip(model.View().Content), " 000 C-1 ...") {
		t.Fatalf("after left:\n%s", model.View().Content)
	}

	press(tea.KeyRight)
	oldPlayer := model.player
	press('r')
	model.player.Update(1.0 / 60)
	if model.player == oldPlayer || model.order != 0 || model.volume != 100 || !strings.Contains(model.View().Content, ">000 C-1 ...") {
		t.Fatalf("after restart:\n%s", model.View().Content)
	}
}

func TestTUIPatternScrollsWithPlayback(t *testing.T) {
	model := testTUI()
	model.player.Update(2) // 120 ms per row: currently on row 16.
	lines := model.patternLines(7, model.row, model.patternRows)
	if len(lines) != 7 || !strings.HasPrefix(lines[1], " 00D") || !strings.HasPrefix(lines[4], "\x1b[7m>010") {
		t.Fatalf("viewport did not follow the playing row: %q", lines)
	}
	model.player.Update(5.65)
	lines = model.patternLines(7, model.row, model.patternRows)
	if len(lines) != 7 || !strings.HasPrefix(lines[1], " 03A") || !strings.HasPrefix(lines[6], "\x1b[7m>03F") {
		t.Fatalf("viewport did not stop at the end of the pattern: %q", lines)
	}
	if !strings.Contains(model.View().Content, "Row: 3F") {
		t.Fatal("playing row in the song info is not in hex")
	}
	model.player.Update(.1)
	if !strings.Contains(model.View().Content, "\x1b[7m>000 E-1 ^^^") {
		t.Fatalf("viewport did not follow the new pattern:\n%s", model.View().Content)
	}
}

func TestTUIPatternScrollsChannelsInNarrowTerminal(t *testing.T) {
	model := testTUI()
	model.Update(tea.WindowSizeMsg{Width: 8, Height: 24})
	model.Update(tea.KeyPressMsg{Code: ']'})
	lines := model.patternLines(3, model.row, model.patternRows)
	if ansi.Strip(lines[0]) != " Row 02 " || ansi.Strip(lines[2]) != " 001 G-1" {
		t.Fatalf("viewport did not scroll to channel 2: %q", lines)
	}
	model.Update(tea.WindowSizeMsg{Width: 12, Height: 24})
	if header := model.patternLines(1, model.row, model.patternRows)[0]; ansi.Strip(header) != " Row 01  02 " {
		t.Fatalf("viewport did not reset on widening: %q", header)
	}
}
