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
	first[0] = []s3m.Note{{ChangeNote: true, Note: 0, ChangeSample: true, SampleNumber: 42}}
	first[1] = []s3m.Note{{ChangeSample: true, SampleNumber: 255}, {ChangeNote: true, Note: 7}}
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
	for _, want := range []string{"Song: Demo Song", "Order: 0/2  Pattern: 0  Row: 00", ">000 C-1 2A ... ..", " 001 ... FF G-1 .."} {
		if !strings.Contains(ansi.Strip(view.Content), want) {
			t.Errorf("view missing %q:\n%s", want, view.Content)
		}
	}
	for _, want := range []string{"\x1b[36m█", "\x1b[32mG-1", "\x1b[93m>000", "\x1b[93m 001", "\x1b[7m C-1"} {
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

func TestTUIShowsRowDurationBesideBPM(t *testing.T) {
	model := testTUI()
	player := model.player.(*s3m.Player)
	for _, test := range []struct {
		speed, bpm int
		want       string
	}{
		{6, 125, "BPM: 125  120 ms/row"},
		{6, 128, "BPM: 128  117.2 ms/row"},
		{3, 125, "BPM: 125  60 ms/row"},
	} {
		player.Speed, player.BPM = test.speed, test.bpm
		if !strings.Contains(model.View().Content, test.want) {
			t.Errorf("view missing %q", test.want)
		}
	}
}

func TestTUISpaceTogglesCenteredPauseDialog(t *testing.T) {
	model := testTUI()
	model.player.Update(1.0 / 60)
	before := model.View().Content
	model.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if !model.paused {
		t.Fatal("Space did not pause")
	}
	lines := strings.Split(ansi.Strip(model.View().Content), "\n")
	left, top := (model.width-18)/2, (model.height-5)/2
	for _, line := range []struct {
		row  int
		text string
	}{
		{top, "┌────────────────┐"},
		{top + 2, "│     Paused     │"},
		{top + 4, "└────────────────┘"},
	} {
		if got := ansi.Cut(lines[line.row], left, left+18); got != line.text {
			t.Errorf("row %d: got %q at center, want %q", line.row, got, line.text)
		}
	}
	if lines[0] != strings.Split(ansi.Strip(before), "\n")[0] {
		t.Error("pause dialog should leave the song header visible")
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if model.paused || model.View().Content != before {
		t.Fatal("Space did not resume and restore the unblocked view")
	}
}

func TestTUIPauseOverlayKeepsBackgroundAligned(t *testing.T) {
	// The wide glyph straddles the right edge of the dialog.
	background := " abcdefghijklmnopqrs界OK"
	lines := tuiPauseOverlay([]string{background, background, background}, 25, 3)
	if got := ansi.Strip(lines[1]); got != " ab│     Paused     │ OK" {
		t.Fatalf("overlay changed the surrounding columns: %q", got)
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
	if model.order != 1 || !strings.Contains(ansi.Strip(model.View().Content), ">000 E-1 .. ^^^ ..") {
		t.Fatalf("after right:\n%s", model.View().Content)
	}
	press(tea.KeyLeft)
	if model.order != 0 || model.row != -1 || !strings.Contains(ansi.Strip(model.View().Content), " 000 C-1 2A ... ..") {
		t.Fatalf("after left:\n%s", model.View().Content)
	}

	press(tea.KeyRight)
	oldPlayer := model.player
	press('r')
	model.player.Update(1.0 / 60)
	if model.player == oldPlayer || model.order != 0 || model.volume != 100 || !strings.Contains(ansi.Strip(model.View().Content), ">000 C-1 2A ... ..") {
		t.Fatalf("after restart:\n%s", model.View().Content)
	}
}

func TestTUIPatternScrollsWithPlayback(t *testing.T) {
	model := testTUI()
	model.player.Update(2) // 120 ms per row: currently on row 16.
	lines := model.patternLines(7, model.row, model.patternRows)
	if len(lines) != 7 || !strings.HasPrefix(ansi.Strip(lines[1]), " 00D") || !strings.HasPrefix(ansi.Strip(lines[4]), ">010") {
		t.Fatalf("viewport did not follow the playing row: %q", lines)
	}
	model.player.Update(5.65)
	lines = model.patternLines(7, model.row, model.patternRows)
	if len(lines) != 7 || !strings.HasPrefix(ansi.Strip(lines[1]), " 03A") || !strings.HasPrefix(ansi.Strip(lines[6]), ">03F") {
		t.Fatalf("viewport did not stop at the end of the pattern: %q", lines)
	}
	if !strings.Contains(model.View().Content, "Row: \x1b[93m3F") {
		t.Fatal("playing row in the song info is not in yellow hex")
	}
	model.player.Update(.1)
	if !strings.Contains(ansi.Strip(model.View().Content), ">000 E-1 .. ^^^ ..") {
		t.Fatalf("viewport did not follow the new pattern:\n%s", model.View().Content)
	}
}

func TestTUITabTogglesInstrumentColumns(t *testing.T) {
	model := testTUI()
	model.Update(tea.WindowSizeMsg{Width: 12, Height: 24})
	line := func() string {
		return ansi.Strip(model.patternLines(2, model.row, model.patternRows)[1])
	}
	if got := line(); got != " 000 C-1 2A" {
		t.Fatalf("expected notes and instruments by default, got %q", got)
	}
	model.Update(tea.KeyPressMsg{Code: ']'})
	model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if got := line(); got != " 000 C-1 ..." {
		t.Fatalf("expected both note-only columns after Tab, got %q", got)
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if got := line(); got != " 000 C-1 2A" {
		t.Fatalf("expected instruments again after Tab, got %q", got)
	}
}

func TestTUIPatternScrollsChannelsInNarrowTerminal(t *testing.T) {
	model := testTUI()
	// One cell fits at 13 columns; the second fits as soon as we reach 14.
	model.Update(tea.WindowSizeMsg{Width: 13, Height: 24})
	model.Update(tea.KeyPressMsg{Code: ']'})
	lines := model.patternLines(3, model.row, model.patternRows)
	if ansi.Strip(lines[0]) != " Row 02    " || ansi.Strip(lines[2]) != " 001 G-1 .." {
		t.Fatalf("viewport did not scroll to channel 2: %q", lines)
	}
	model.Update(tea.WindowSizeMsg{Width: 14, Height: 24})
	lines = model.patternLines(3, model.row, model.patternRows)
	if ansi.Strip(lines[0]) != "Row 01   02   " || ansi.StringWidth(lines[1]) != 14 {
		t.Fatalf("viewport did not fill the available width: %q", lines)
	}
	model.Update(tea.WindowSizeMsg{Width: 8, Height: 24})
	if line := ansi.Strip(model.patternLines(2, model.row, model.patternRows)[1]); line != " 000 C-1" {
		t.Fatalf("expected a note-only column when an instrument would not fit: %q", line)
	}
}

func TestTUIInstrumentBoxShowsPlayingVoicesWhenItFits(t *testing.T) {
	rows := make([][]s3m.Note, 64)
	rows[0] = []s3m.Note{
		{ChangeNote: true, Note: 0x40, ChangeSample: true, SampleNumber: 1},
		{ChangeNote: true, Note: 0x40, ChangeSample: true, SampleNumber: 2},
	}
	rows[1] = []s3m.Note{{ChangeNote: true, Note: 254}}
	file := &s3m.S3MFile{
		Orders: []byte{0}, ChannelMap: map[int]int{0: 0, 1: 1}, Patterns: []s3m.Pattern{{Rows: rows}},
		Instruments: []s3m.Instrument{
			{Name: "Bass", MiddleC: 8363, Loop: true, LoopEnd: 4, Data: []float32{0, 1, 0, -1}},
			{Name: "Drum\nKit", MiddleC: 8363, Loop: true, LoopEnd: 4, Data: []float32{0, 1, 0, -1}},
		},
	}
	model := newTrackerTUI(s3m.MakePlayer(file, 48000), 48000)
	model.player.Update(.03)
	view := func() string { return ansi.Strip(model.View().Content) }
	for _, want := range []string{"Row", "┌ Instruments", "│ 01 Bass", "│ 02 Drum Kit"} {
		if !strings.Contains(view(), want) {
			t.Fatalf("missing %q:\n%s", want, view())
		}
	}
	model.player.Update(.11)
	if !strings.Contains(view(), "│ 01 —") || !strings.Contains(view(), "│ 02 Drum Kit") {
		t.Fatalf("expected only the sustained voice to be named:\n%s", view())
	}
	model.Update(tea.WindowSizeMsg{Width: 60, Height: 8})
	model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if !strings.Contains(view(), "│ 02 Drum Kit") || strings.Contains(view(), "│ 01 —") {
		t.Fatalf("instrument box did not scroll:\n%s", view())
	}
	model.Update(tea.WindowSizeMsg{Width: 28, Height: 24})
	if strings.Contains(view(), "┌ Instruments") || model.channelLayout().count != 2 {
		t.Fatalf("instrument box should yield to the channel grid:\n%s", view())
	}
}

func TestTUIUsesCompactColumnsWhenSpaceIsLimited(t *testing.T) {
	channelMap := make(map[int]int)
	for ch := range 32 {
		channelMap[ch] = ch
	}
	file := &s3m.S3MFile{Orders: []byte{0}, ChannelMap: channelMap}
	model := newTrackerTUI(s3m.MakePlayer(file, 48000), 48000)
	for _, test := range []struct {
		notesOnly bool
		count     int
		last      string
	}{{false, 15, "15"}, {true, 25, "25"}} {
		model.notesOnly = test.notesOnly
		layout := model.channelLayout()
		lines := model.patternLines(2, model.row, model.patternRows)
		if layout.count != test.count || !strings.HasSuffix(strings.TrimSpace(ansi.Strip(lines[0])), test.last) {
			t.Errorf("notes only %v: expected %d channels, got %q", test.notesOnly, test.count, lines[0])
		}
		for _, line := range lines {
			if width := ansi.StringWidth(line); width != 79 {
				t.Errorf("notes only %v: got line width %d, want 79", test.notesOnly, width)
			}
		}
	}
}
