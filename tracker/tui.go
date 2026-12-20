//go:build !js

package main

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/ebitengine/oto/v3"
)

const tuiFrame = time.Second / 60

var (
	tuiTitleStyle     = ansi.NewStyle(ansi.AttrBold, ansi.AttrYellowForegroundColor)
	tuiSpectrumStyle  = ansi.NewStyle(ansi.AttrCyanForegroundColor)
	tuiColumnsStyle   = ansi.NewStyle(ansi.AttrBold, ansi.AttrBrightBlueForegroundColor)
	tuiNoteStyle      = ansi.NewStyle(ansi.AttrGreenForegroundColor)
	tuiActiveRowStyle = ansi.NewStyle(ansi.AttrReverse)
)

type tuiTick time.Time

func nextTUITick() tea.Cmd {
	return tea.Tick(tuiFrame, func(now time.Time) tea.Msg { return tuiTick(now) })
}

type trackerTUI struct {
	player     TrackerPlayer
	rate       int
	audio      *oto.Context
	output     *oto.Player
	pcm        *tuiPCM
	spectrum   *spectrum
	volume     int
	lastTick   time.Time
	err        error
	playbackMu sync.Mutex // Guards synthesis and the playback snapshot read by View.

	width, height       int
	row, order, pattern int
	patternRows         [][]tuiNote
	firstChannel        int
	notesOnly           bool
}

func newTrackerTUI(player TrackerPlayer, rate int) *trackerTUI {
	model := &trackerTUI{
		rate: rate, spectrum: newSpectrum(rate), volume: 60,
		width: 80, height: 24,
	}
	model.bindPlayer(player)
	return model
}

func (model *trackerTUI) bindPlayer(player TrackerPlayer) {
	model.player = player
	model.clearPlaybackView()
	player.SetOnChangeRow(func(row int) {
		// Capture the pattern here: Update can advance to a new order before
		// it starts playing that order's first row.
		if pattern := player.GetPattern(); pattern != model.pattern {
			model.capturePattern(pattern)
		}
		model.row, model.order = row, player.GetCurrentOrder()
	})
}

type tuiNote struct {
	name       string
	instrument string
}

func (model *trackerTUI) capturePattern(pattern int) {
	model.pattern = pattern
	model.patternRows = nil
	if pattern < 0 {
		return
	}
	player := model.player
	model.patternRows = make([][]tuiNote, player.GetPatternRowCount())
	for row := range model.patternRows {
		notes := make([]tuiNote, player.GetChannelCount())
		for channel := range notes {
			cell := tuiNote{name: "...", instrument: ".."}
			if note, ok := player.GetRowNoteInfo(channel, row); ok {
				if name := note.GetName(); name != "" && name != "---" {
					cell.name = name
				}
				// Instrument IDs are bytes. Two hex digits keep the columns compact.
				if sample := strings.TrimSpace(note.GetSampleName()); sample != "" && sample[0] >= '0' && sample[0] <= '9' {
					if id, err := strconv.ParseUint(sample, 10, 8); err == nil && id != 0 {
						cell.instrument = fmt.Sprintf("%02X", id)
					}
				}
			}
			notes[channel] = cell
		}
		model.patternRows[row] = notes
	}
}

func (model *trackerTUI) clearPlaybackView() {
	model.row, model.order = -1, model.player.GetCurrentOrder()
	model.capturePattern(model.player.GetPattern())
	clear(model.spectrum.levels[:])
	model.lastTick = time.Time{}
}

func (model *trackerTUI) newPCM() *tuiPCM {
	player := model.player
	return newTUIPCM(model.rate, func(frames int) {
		model.playbackMu.Lock()
		defer model.playbackMu.Unlock()
		player.Update(float32(frames) / float32(model.rate))
	}, player.GetChannelReaders())
}

func (model *trackerTUI) openAudio() {
	if model.audio == nil {
		return
	}
	model.pcm = model.newPCM()
	model.output = model.audio.NewPlayer(model.pcm)
	model.output.SetBufferSize((model.rate / 20) * stereoFrameBytes) // 50 ms, frame aligned.
	model.output.SetVolume(float64(model.volume) / 100)
	model.output.Play()
}

func (model *trackerTUI) closeAudio() {
	if model.output != nil {
		// Wait for any in-flight synthesis before changing or replacing the player.
		model.output.PauseAndStopReading()
		model.output.Close()
		model.output = nil
		model.pcm = nil
	}
}

func (model *trackerTUI) refreshSpectrum(now time.Time) error {
	if err := model.audio.Err(); err != nil {
		return err
	}
	if err := model.output.Err(); err != nil {
		return err
	}
	elapsed := now.Sub(model.lastTick)
	if model.lastTick.IsZero() {
		elapsed = tuiFrame
	}
	model.lastTick = now
	model.spectrum.update(model.pcm, float64(model.volume)/100, elapsed.Seconds())
	return nil
}

func (model *trackerTUI) Init() tea.Cmd { return nextTUITick() }

func (model *trackerTUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		model.width, model.height = max(1, msg.Width), max(1, msg.Height)
		model.scrollChannels(0)
	case tuiTick:
		if model.err = model.refreshSpectrum(time.Time(msg)); model.err != nil {
			return model, tea.Quit
		}
		return model, nextTUITick()
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			return model, tea.Quit
		case "-", "=":
			delta := 5
			if msg.String() == "-" {
				delta = -delta
			}
			model.volume = min(100, max(0, model.volume+delta))
			if model.output != nil {
				model.output.SetVolume(float64(model.volume) / 100)
			}
		case "tab":
			model.notesOnly = !model.notesOnly
			model.scrollChannels(0)
		case "[":
			model.scrollChannels(-1)
		case "]":
			model.scrollChannels(1)
		case "left", "right":
			model.closeAudio()
			if msg.String() == "left" {
				model.player.PreviousOrder()
			} else {
				model.player.NextOrder()
			}
			if player, ok := model.player.(interface{ DiscardAudio() }); ok {
				player.DiscardAudio()
			}
			model.clearPlaybackView()
			model.openAudio()
		case "r":
			model.closeAudio()
			if player := restartPlayback(model.player, model.rate); player != nil {
				model.bindPlayer(player)
			}
			model.openAudio()
		}
	}
	return model, nil
}

func (model *trackerTUI) spectrumLines(height int) []string {
	const blocks = " ▁▂▃▄▅▆▇█"
	glyphs := []rune(blocks)
	bars := min(spectrumBars, model.width)
	var levels [spectrumBars]int
	for bar := range bars {
		bands := model.spectrum.levels[bar*spectrumBars/bars : (bar+1)*spectrumBars/bars]
		for _, band := range bands {
			levels[bar] = max(levels[bar], int(math.Round(band*float64(height*8))))
		}
	}
	lines := make([]string, 0, height)
	for row := height - 1; row >= 0; row-- {
		var line strings.Builder
		for bar := range bars {
			line.WriteRune(glyphs[min(8, max(0, levels[bar]-row*8))])
		}
		lines = append(lines, tuiSpectrumStyle.Styled(line.String()))
	}
	return lines
}

const (
	tuiRowWidth        = 4
	tuiNoteWidth       = 4 // Space and three-character pitch.
	tuiInstrumentWidth = 3 // Space and two hex digits.
)

func (model *trackerTUI) channelWidth() int {
	const fullWidth = tuiNoteWidth + tuiInstrumentWidth
	if model.notesOnly || model.width < tuiRowWidth+fullWidth {
		return tuiNoteWidth // Also keep the pitch visible in very narrow terminals.
	}
	return fullWidth
}

func (model *trackerTUI) visibleChannels() int {
	return max(0, (model.width-tuiRowWidth)/model.channelWidth())
}

func (model *trackerTUI) scrollChannels(delta int) {
	limit := max(0, model.player.GetChannelCount()-model.visibleChannels())
	model.firstChannel = min(limit, max(0, model.firstChannel+delta))
}

func (model *trackerTUI) patternLines(height, playingRow int, rows [][]tuiNote) []string {
	if height < 1 {
		return nil
	}
	lastChannel := min(model.firstChannel+model.visibleChannels(), model.player.GetChannelCount())
	width := model.channelWidth()
	var header strings.Builder
	header.WriteString(" Row")
	for channel := model.firstChannel; channel < lastChannel; channel++ {
		fmt.Fprintf(&header, " %02d%s", channel+1, strings.Repeat(" ", width-3))
	}
	lines := []string{tuiColumnsStyle.Styled(header.String())}

	// Keep the current row near the middle, without scrolling past either end.
	visibleRows := min(height-1, len(rows))
	start := min(max(0, playingRow-visibleRows/2), len(rows)-visibleRows)
	for row := start; row < start+visibleRows; row++ {
		var line strings.Builder
		marker := ' '
		if row == playingRow {
			marker = '>'
		}
		fmt.Fprintf(&line, "%c%03X", marker, row)
		for channel := model.firstChannel; channel < lastChannel; channel++ {
			note := rows[row][channel]
			pitch := fmt.Sprintf(" %-3.3s", note.name)
			if row != playingRow && note.name != "..." {
				pitch = tuiNoteStyle.Styled(pitch)
			}
			line.WriteString(pitch)
			if width > tuiNoteWidth {
				line.WriteByte(' ')
				line.WriteString(note.instrument)
			}
		}
		text := line.String()
		if row == playingRow {
			text = tuiActiveRowStyle.Styled(text)
		}
		lines = append(lines, text)
	}
	return lines
}

func (model *trackerTUI) View() tea.View {
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, model.player.GetName()))
	if name == "" {
		name = "(untitled)"
	}
	model.playbackMu.Lock()
	playingRow, order, pattern := model.row, model.order, model.pattern
	rows := model.patternRows // Immutable after capture; safe to format outside the lock.
	speed, bpm := model.player.GetSpeed(), model.player.GetBPM()
	model.playbackMu.Unlock()
	row := "--"
	if playingRow >= 0 {
		row = fmt.Sprintf("%02X", playingRow)
	}
	controls := "-/= Volume  ←/→ Order  r Restart  q Quit  Tab Notes/Inst"
	if model.player.GetChannelCount() > model.visibleChannels() {
		controls += "  [/] Channels"
	}
	lines := []string{
		tuiTitleStyle.Styled("Song: " + name),
		fmt.Sprintf("Order: %d/%d  Pattern: %d  Row: %s", order, model.player.GetSongLength(), pattern, row),
		fmt.Sprintf("Speed: %d  BPM: %d  Volume: %d%%", speed, bpm, model.volume),
		controls,
	}
	barHeight := 4
	if model.height < 16 {
		barHeight = 1
	}
	lines = append(lines, model.spectrumLines(barHeight)...)
	lines = append(lines, model.patternLines(model.height-len(lines), playingRow, rows)...)
	lines = lines[:min(len(lines), model.height)]
	for index, line := range lines {
		lines[index] = ansi.Truncate(line, model.width, "")
	}
	view := tea.NewView(strings.Join(lines, "\n"))
	view.AltScreen = true
	return view
}

func runTUI(player TrackerPlayer, rate int, quit context.Context) error {
	if player.GetSongLength() == 0 {
		return fmt.Errorf("module has no orders to play")
	}
	audio, ready, err := oto.NewContext(&oto.NewContextOptions{
		SampleRate: rate, ChannelCount: 2, Format: oto.FormatFloat32LE,
	})
	if err != nil {
		return err
	}
	select {
	case <-ready:
		if err := audio.Err(); err != nil {
			return err
		}
	case <-quit.Done():
		return quit.Err()
	}
	model := newTrackerTUI(player, rate)
	model.audio = audio
	defer model.closeAudio()
	model.openAudio()
	program := tea.NewProgram(model, tea.WithContext(quit), tea.WithoutSignalHandler())
	if _, err := program.Run(); err != nil {
		return err
	}
	return model.err
}
