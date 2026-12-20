//go:build !js

package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/ebitengine/oto/v3"
)

const tuiFrame = time.Second / 60

type tuiTick time.Time

func nextTUITick() tea.Cmd {
	return tea.Tick(tuiFrame, func(now time.Time) tea.Msg { return tuiTick(now) })
}

type trackerTUI struct {
	player   TrackerPlayer
	rate     int
	audio    *oto.Context
	channels []*oto.Player
	spectrum *spectrum
	volume   int
	lastTick time.Time
	err      error

	width, height       int
	row, order, pattern int
	notes               []string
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
	model.notes = make([]string, player.GetChannelCount())
	model.clearPlaybackView()
	player.SetOnChangeRow(func(row int) {
		// Capture the row while the corresponding pattern is still current.
		model.row, model.order, model.pattern = row, player.GetCurrentOrder(), player.GetPattern()
		for channel := range model.notes {
			model.notes[channel] = "..."
			if note, ok := player.GetRowNoteInfo(channel, row); ok {
				model.notes[channel] = note.GetName()
			}
		}
	})
}

func (model *trackerTUI) clearPlaybackView() {
	model.row, model.order, model.pattern = -1, model.player.GetCurrentOrder(), model.player.GetPattern()
	clear(model.notes)
	clear(model.spectrum.levels[:])
	model.lastTick = time.Time{}
}

func (model *trackerTUI) closeAudio() {
	for _, channel := range model.channels {
		channel.Close()
	}
	model.channels = nil
}

func (model *trackerTUI) advance(now time.Time) error {
	if err := model.audio.Err(); err != nil {
		return err
	}
	firstTick := model.lastTick.IsZero()
	elapsed := min(now.Sub(model.lastTick), 100*time.Millisecond)
	if firstTick {
		// Prime the channel buffers before handing them to the device.
		elapsed = 2 * tuiFrame
	}
	model.lastTick = now
	model.player.Update(float32(elapsed.Seconds()))
	gain := float64(model.volume) / 100
	if firstTick {
		for _, reader := range model.player.GetChannelReaders() {
			channel := model.audio.NewPlayer(playbackPCM{reader})
			channel.SetBufferSize(model.rate * 8 / 50) // 20 ms of stereo float32 PCM
			channel.SetVolume(gain)
			model.channels = append(model.channels, channel)
			channel.Play()
		}
	}
	for _, channel := range model.channels {
		if err := channel.Err(); err != nil {
			return err
		}
	}
	source, _ := model.player.(spectrumSource)
	model.spectrum.update(source, gain, elapsed.Seconds())
	return nil
}

func (model *trackerTUI) Init() tea.Cmd { return nextTUITick() }

func (model *trackerTUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		model.width, model.height = max(1, msg.Width), max(1, msg.Height)
	case tuiTick:
		if model.err = model.advance(time.Time(msg)); model.err != nil {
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
			for _, channel := range model.channels {
				channel.SetVolume(float64(model.volume) / 100)
			}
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
		case "r":
			if player := restartPlayback(model.player, model.rate); player != nil {
				model.closeAudio()
				model.bindPlayer(player)
			}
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
		lines = append(lines, line.String())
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
	row := "--"
	if model.row >= 0 {
		row = fmt.Sprintf("%02d", model.row)
	}
	lines := []string{
		"Song: " + name,
		fmt.Sprintf("Order: %d/%d  Pattern: %d  Row: %s", model.order, model.player.GetSongLength(), model.pattern, row),
		fmt.Sprintf("Speed: %d  BPM: %d  Volume: %d%%", model.player.GetSpeed(), model.player.GetBPM(), model.volume),
		"-/= Volume  ←/→ Order  r Restart  q Quit",
		"Frequency (low → high)",
	}
	barHeight := 4
	if model.height < 16 {
		barHeight = 1
	}
	lines = append(lines, model.spectrumLines(barHeight)...)
	lines = append(lines, "Notes (channel: note)")
	columns := max(1, model.width/8)
	for start := 0; start < len(model.notes); start += columns {
		var line strings.Builder
		for channel := start; channel < min(start+columns, len(model.notes)); channel++ {
			note := model.notes[channel]
			if note == "" {
				note = "..."
			}
			fmt.Fprintf(&line, "%02d: %-3s ", channel+1, note)
		}
		lines = append(lines, line.String())
	}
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
	program := tea.NewProgram(model, tea.WithContext(quit), tea.WithoutSignalHandler())
	if _, err := program.Run(); err != nil {
		return err
	}
	return model.err
}
