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
	tuiTitleStyle      = ansi.NewStyle(ansi.AttrBold, ansi.AttrYellowForegroundColor)
	tuiSpectrumStyle   = ansi.NewStyle(ansi.AttrCyanForegroundColor)
	tuiColumnsStyle    = ansi.NewStyle(ansi.AttrBold, ansi.AttrBrightBlueForegroundColor)
	tuiNoteStyle       = ansi.NewStyle(ansi.AttrGreenForegroundColor)
	tuiAltNoteStyle    = ansi.NewStyle(ansi.AttrBrightCyanForegroundColor)
	tuiInstrumentStyle = ansi.NewStyle(ansi.AttrYellowForegroundColor)
	tuiRowIDStyle      = ansi.NewStyle(ansi.AttrBrightYellowForegroundColor)
	tuiActiveRowStyle  = ansi.NewStyle(ansi.AttrReverse)
	tuiPausedStyle     = ansi.NewStyle(ansi.AttrBold, ansi.AttrBrightCyanForegroundColor)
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
	paused     bool
	lastTick   time.Time
	err        error
	playbackMu sync.Mutex // Guards synthesis and the playback snapshot read by View.

	width, height       int
	row, order, pattern int
	patternRows         [][]tuiNote
	firstChannel        int
	firstInstrument     int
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
	if !model.paused {
		model.output.Play()
	}
}

func (model *trackerTUI) togglePause() {
	model.paused = !model.paused
	if model.output != nil {
		if model.paused {
			// Pause alone still permits Oto to read ahead and advance playback.
			model.output.PauseAndStopReading()
		} else {
			model.output.Play()
		}
	}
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
	if !model.paused {
		model.spectrum.update(model.pcm, float64(model.volume)/100, elapsed.Seconds())
	}
	return nil
}

func (model *trackerTUI) Init() tea.Cmd { return nextTUITick() }

func (model *trackerTUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		model.width, model.height = max(1, msg.Width), max(1, msg.Height)
		model.scrollChannels(0)
		model.scrollInstruments(0)
	case tuiTick:
		if model.err = model.refreshSpectrum(time.Time(msg)); model.err != nil {
			return model, tea.Quit
		}
		return model, nextTUITick()
	case tea.KeyPressMsg:
		if msg.Code == tea.KeySpace && msg.Mod == 0 {
			model.togglePause()
			return model, nil
		}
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
		case "up":
			model.scrollInstruments(-1)
		case "down":
			model.scrollInstruments(1)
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
	tuiRowWidth         = 4
	tuiNoteWidth        = 3
	tuiInstrumentWidth  = 2
	tuiInstrumentBoxGap = 2
	tuiInstrumentBoxMin = 22
	tuiInstrumentBoxMax = 32
)

type tuiChannelLayout struct {
	count, width       int
	instrumentBoxWidth int
	gap, instrumentGap string
	showInstruments    bool
}

func (model *trackerTUI) channelLayout() tuiChannelLayout {
	available := max(0, model.width-tuiRowWidth)
	layout := tuiChannelLayout{width: tuiNoteWidth}
	if !model.notesOnly && available >= tuiNoteWidth+tuiInstrumentWidth {
		layout.width += tuiInstrumentWidth
		layout.showInstruments = true
	}
	layout.count = min(model.player.GetChannelCount(), available/layout.width)
	if layout.count == 0 {
		return layout
	}
	// The side panel uses spare room, never space needed for a channel.
	minPanelSpace := tuiInstrumentBoxGap + tuiInstrumentBoxMin
	reservePanel := model.patternHeight() >= 3 && available-layout.count*layout.width >= minPanelSpace
	if reservePanel {
		available -= minPanelSpace
	}
	// Pack whole columns first. Only add spacing if it won't hide a channel.
	if available >= layout.count*(layout.width+1) {
		layout.gap = " "
		layout.width++
	}
	if layout.showInstruments && available >= layout.count*(layout.width+1) {
		layout.instrumentGap = " "
		layout.width++
	}
	if reservePanel {
		layout.instrumentBoxWidth = min(tuiInstrumentBoxMax, tuiInstrumentBoxMin+available-layout.count*layout.width)
	}
	return layout
}

func (model *trackerTUI) scrollChannels(delta int) {
	limit := model.player.GetChannelCount() - model.channelLayout().count
	model.firstChannel = min(limit, max(0, model.firstChannel+delta))
}

func (model *trackerTUI) spectrumRows() int {
	if model.height < 16 {
		return 1
	}
	return 4
}

func (model *trackerTUI) patternHeight() int {
	const headerRows = 4
	return model.height - headerRows - model.spectrumRows()
}

func (model *trackerTUI) scrollInstruments(delta int) {
	limit := max(0, model.player.GetChannelCount()-max(0, model.patternHeight()-2))
	model.firstInstrument = min(limit, max(0, model.firstInstrument+delta))
}

func (model *trackerTUI) patternLines(height, playingRow int, rows [][]tuiNote) []string {
	if height < 1 {
		return nil
	}
	layout := model.channelLayout()
	lastChannel := model.firstChannel + layout.count
	var header strings.Builder
	if layout.gap == "" {
		header.WriteString("Row ")
	} else {
		header.WriteString(" Row")
	}
	headerPadding := strings.Repeat(" ", layout.width-len(layout.gap)-2)
	for channel := model.firstChannel; channel < lastChannel; channel++ {
		fmt.Fprintf(&header, "%s%02d%s", layout.gap, channel+1, headerPadding)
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
		rowID := tuiRowIDStyle.Styled(fmt.Sprintf("%c%03X", marker, row))
		for channel := model.firstChannel; channel < lastChannel; channel++ {
			note := rows[row][channel]
			line.WriteString(layout.gap)
			pitch := fmt.Sprintf("%-3.3s", note.name)
			if row != playingRow && note.name != "..." {
				style := tuiNoteStyle
				if layout.gap == "" && channel%2 != 0 {
					style = tuiAltNoteStyle
				}
				pitch = style.Styled(pitch)
			}
			line.WriteString(pitch)
			if layout.showInstruments {
				line.WriteString(layout.instrumentGap)
				instrument := note.instrument
				if row != playingRow && instrument != ".." {
					instrument = tuiInstrumentStyle.Styled(instrument)
				}
				line.WriteString(instrument)
			}
		}
		text := line.String()
		if row == playingRow {
			text = tuiActiveRowStyle.Styled(text)
		}
		lines = append(lines, rowID+text)
	}
	return lines
}

func tuiLabel(name string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, name))
}

func tuiInstrumentBox(names []string, first, width, height int) []string {
	inner := width - 2
	last := min(first+height-2, len(names))
	title := " Instruments "
	if first > 0 || last < len(names) {
		title = " Instruments ↑/↓ "
	}
	lines := []string{tuiColumnsStyle.Styled("┌" + title + strings.Repeat("─", inner-ansi.StringWidth(title)) + "┐")}
	for channel := first; channel < last; channel++ {
		name := tuiLabel(names[channel])
		if name == "" {
			name = "—"
		}
		line := ansi.Truncate(fmt.Sprintf(" %02d %s", channel+1, name), inner, "…")
		lines = append(lines, "│"+line+strings.Repeat(" ", inner-ansi.StringWidth(line))+"│")
	}
	return append(lines, "└"+strings.Repeat("─", inner)+"┘")
}

func joinTUIPanels(pattern, box []string, patternWidth int) []string {
	lines := make([]string, max(len(pattern), len(box)))
	copy(lines, pattern)
	for index, line := range box {
		padding := max(0, patternWidth+tuiInstrumentBoxGap-ansi.StringWidth(lines[index]))
		lines[index] += strings.Repeat(" ", padding) + line
	}
	return lines
}

func tuiPauseOverlay(lines []string, width, height int) []string {
	const label = "Paused"
	boxWidth := min(width, 18)
	var box []string
	if height >= 3 && boxWidth >= 2 {
		inner := boxWidth - 2
		text := ansi.Truncate(label, inner, "")
		padding := inner - ansi.StringWidth(text)
		middle := "│" + strings.Repeat(" ", padding/2) + text + strings.Repeat(" ", padding-padding/2) + "│"
		box = []string{"┌" + strings.Repeat("─", inner) + "┐", middle, "└" + strings.Repeat("─", inner) + "┘"}
		if height >= 5 {
			blank := "│" + strings.Repeat(" ", inner) + "│"
			box = []string{box[0], blank, middle, blank, box[2]}
		}
	} else {
		text := ansi.Truncate(label, boxWidth, "")
		boxWidth = ansi.StringWidth(text)
		box = []string{text}
	}
	left, top := (width-boxWidth)/2, (height-len(box))/2
	right := left + boxWidth
	for top+len(box) > len(lines) {
		lines = append(lines, "")
	}
	for row, dialog := range box {
		background := lines[top+row]
		before := ansi.Truncate(background, left, "")
		after := ansi.TruncateLeft(background, right, "")
		remaining := max(0, ansi.StringWidth(background)-right)
		if ansi.StringWidth(after) > remaining {
			// Don't draw half of a wide character across the dialog's right edge.
			_, cells := ansi.FirstGraphemeCluster(ansi.Strip(after), ansi.GraphemeWidth)
			after = ansi.TruncateLeft(after, cells, "")
		}
		lines[top+row] = before + strings.Repeat(" ", left-ansi.StringWidth(before)) + tuiPausedStyle.Styled(dialog) +
			strings.Repeat(" ", max(0, remaining-ansi.StringWidth(after))) + after
	}
	return lines
}

func (model *trackerTUI) View() tea.View {
	name := tuiLabel(model.player.GetName())
	if name == "" {
		name = "(untitled)"
	}
	layout := model.channelLayout()
	model.playbackMu.Lock()
	playingRow, order, pattern := model.row, model.order, model.pattern
	rows := model.patternRows // Immutable after capture; safe to format outside the lock.
	speed, bpm := model.player.GetSpeed(), model.player.GetBPM()
	var instruments []string
	if layout.instrumentBoxWidth > 0 {
		if source, ok := model.player.(interface{ GetPlayingInstrumentName(int) string }); ok {
			instruments = make([]string, model.player.GetChannelCount())
			for index := range instruments {
				instruments[index] = source.GetPlayingInstrumentName(index)
			}
		}
	}
	model.playbackMu.Unlock()
	row := "--"
	if playingRow >= 0 {
		row = fmt.Sprintf("%02X", playingRow)
	}
	rowTime := "--"
	if speed > 0 && bpm > 0 {
		// Tracker speed is ticks per row, and a tick lasts 2.5 / BPM seconds.
		ms := 2500 * float64(speed) / float64(bpm)
		rowTime = fmt.Sprintf("%g", math.Round(ms*10)/10)
	}
	controls := "-/= Vol  ←/→ Order  Space Pause  r Restart  q Quit  Tab Notes/Inst"
	if model.player.GetChannelCount() > layout.count {
		controls += "  [/] Channels"
	}
	lines := []string{
		tuiTitleStyle.Styled("Song: " + name),
		fmt.Sprintf("Order: %d/%d  Pattern: %d  Row: %s", order, model.player.GetSongLength(), pattern, tuiRowIDStyle.Styled(row)),
		fmt.Sprintf("Speed: %d  BPM: %d  %s ms/row  Volume: %d%%", speed, bpm, rowTime, model.volume),
		controls,
	}
	lines = append(lines, model.spectrumLines(model.spectrumRows())...)
	height := model.patternHeight()
	grid := model.patternLines(height, playingRow, rows)
	if len(instruments) > 0 {
		box := tuiInstrumentBox(instruments, model.firstInstrument, layout.instrumentBoxWidth, height)
		grid = joinTUIPanels(grid, box, tuiRowWidth+layout.count*layout.width)
	}
	lines = append(lines, grid...)
	lines = lines[:min(len(lines), model.height)]
	for index, line := range lines {
		lines[index] = ansi.Truncate(line, model.width, "")
	}
	if model.paused {
		lines = tuiPauseOverlay(lines, model.width, model.height)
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
