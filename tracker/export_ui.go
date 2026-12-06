package main

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	uiimage "github.com/ebitenui/ebitenui/image"
	"github.com/ebitenui/ebitenui/widget"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/kazzmir/tracker/internal/audioexport"
)

func makeExportWindow(system SystemInterface, face *text.Face, image *widget.ButtonImage, onClose func()) (*widget.Window, func()) {
	var window *widget.Window
	var job *exportJob
	var stopping bool
	var result exportResult
	title := widget.NewContainer(
		widget.ContainerOpts.BackgroundImage(image.Idle),
		widget.ContainerOpts.Layout(widget.NewAnchorLayout()),
	)
	title.AddChild(widget.NewText(widget.TextOpts.Text("Export Audio", face, color.White),
		widget.TextOpts.WidgetOpts(widget.WidgetOpts.LayoutData(widget.AnchorLayoutData{
			HorizontalPosition: widget.AnchorLayoutPositionCenter,
			VerticalPosition:   widget.AnchorLayoutPositionCenter,
		})),
	))
	contents := widget.NewContainer(
		widget.ContainerOpts.Layout(widget.NewRowLayout(
			widget.RowLayoutOpts.Direction(widget.DirectionVertical),
			widget.RowLayoutOpts.Padding(widget.NewInsetsSimple(12)),
			widget.RowLayoutOpts.Spacing(8),
		)),
		widget.ContainerOpts.BackgroundImage(uiimage.NewNineSliceColor(color.NRGBA{R: 14, G: 79, B: 101, A: 255})),
	)
	row := func() *widget.Container {
		return widget.NewContainer(widget.ContainerOpts.Layout(widget.NewRowLayout(widget.RowLayoutOpts.Spacing(8))))
	}
	button := func(label string, click func()) *widget.Button {
		return widget.NewButton(
			widget.ButtonOpts.Image(image),
			widget.ButtonOpts.Text(label, face, &widget.ButtonTextColor{Idle: color.White, Disabled: color.NRGBA{R: 160, G: 160, B: 160, A: 255}}),
			widget.ButtonOpts.TextPadding(widget.NewInsetsSimple(5)),
			widget.ButtonOpts.ClickedHandler(func(*widget.ButtonClickedEventArgs) { click() }),
		)
	}

	duration := row()
	durationLabel := fmt.Sprintf("Minutes (%g–%d):", audioexport.MinMinutes, audioexport.MaxMinutes)
	duration.AddChild(widget.NewText(widget.TextOpts.Text(durationLabel, face, color.White)))
	input := widget.NewTextInput(
		widget.TextInputOpts.Face(face),
		widget.TextInputOpts.Image(&widget.TextInputImage{Idle: uiimage.NewNineSliceColor(color.NRGBA{R: 32, G: 32, B: 32, A: 255})}),
		widget.TextInputOpts.Color(&widget.TextInputColor{Idle: color.White, Caret: color.White}),
		widget.TextInputOpts.Padding(widget.NewInsetsSimple(4)),
		widget.TextInputOpts.WidgetOpts(widget.WidgetOpts.MinSize(100, 28)),
	)
	input.SetText("1")
	duration.AddChild(input)
	contents.AddChild(duration)

	var status *widget.Text
	setStatus := func(message string) {
		if status.Label != message {
			status.Label = message
			window.RequestRelayout()
		}
	}
	var mp3Button, oggButton, stopRenderButton, playButton, stopButton, saveButton *widget.Button
	refresh := func() {
		mp3Button.GetWidget().Disabled = job != nil
		oggButton.GetWidget().Disabled = job != nil
		stopWidget := stopRenderButton.GetWidget()
		stopWidget.Disabled = job == nil || stopping
		if stopWidget.Disabled {
			stopWidget.SetVisibility(widget.Visibility_Hide)
		} else {
			stopWidget.SetVisibility(widget.Visibility_Show)
		}
		playButton.GetWidget().Disabled = len(result.data) == 0
		stopButton.GetWidget().Disabled = len(result.data) == 0
		saveButton.GetWidget().Disabled = len(result.data) == 0
	}
	render := func(format audioexport.Format) {
		minutes, err := strconv.ParseFloat(strings.TrimSpace(input.GetText()), 64)
		if err != nil {
			setStatus(fmt.Sprintf("Enter %g to %d minutes (for example, 1.5).", audioexport.MinMinutes, audioexport.MaxMinutes))
			return
		}
		job, err = system.startExport(minutes, format)
		if err != nil {
			setStatus(fmt.Sprintf("Export: %v", err))
			return
		}
		system.stopExport()
		result = exportResult{}
		setStatus("Rendering… 0%")
		refresh()
	}
	status = widget.NewText(
		widget.TextOpts.Text("Renders from the start and loops as needed.", face, color.White),
		widget.TextOpts.MaxWidth(425),
		widget.TextOpts.WidgetOpts(
			widget.WidgetOpts.LayoutData(widget.RowLayoutData{Position: widget.RowLayoutPositionCenter}),
			widget.WidgetOpts.OnUpdate(func(widget.HasWidget) {
				if job == nil {
					return
				}
				select {
				case result = <-job.result:
					job = nil
					stopping = false
					fileLabel := result.name + " (" + formatExportSize(len(result.data)) + ")"
					switch {
					case errors.Is(result.err, context.Canceled):
						if len(result.data) != 0 {
							setStatus("Partial export ready: " + fileLabel)
						} else {
							setStatus("Stopped before any audio was rendered.")
						}
					case result.err != nil:
						setStatus(fmt.Sprintf("Export failed: %v", result.err))
					default:
						setStatus("Ready: " + fileLabel)
					}
					refresh()
				default:
					if !stopping {
						setStatus(fmt.Sprintf("Rendering… %d%%", job.progress.Load()))
					}
				}
			})),
	)
	formats := row()
	mp3Button = button("Render MP3", func() { render(audioexport.MP3) })
	oggButton = button("Render Ogg Vorbis", func() { render(audioexport.Ogg) })
	formats.AddChild(mp3Button)
	formats.AddChild(oggButton)
	contents.AddChild(formats)

	red := color.NRGBA{R: 255, G: 110, B: 110, A: 255}
	stopRenderButton = widget.NewButton(
		widget.ButtonOpts.Image(image),
		widget.ButtonOpts.Text("×", face, &widget.ButtonTextColor{Idle: red, Hover: red, Pressed: red}),
		widget.ButtonOpts.TextPadding(&widget.Insets{Left: 6, Right: 6}),
		widget.ButtonOpts.ClickedHandler(func(*widget.ButtonClickedEventArgs) {
			if job != nil && !stopping {
				stopping = true
				job.cancel()
				setStatus("Stopping render…")
				refresh()
			}
		}),
	)
	progressRow := row()
	progressRow.AddChild(status)
	progressRow.AddChild(stopRenderButton)
	contents.AddChild(progressRow)

	closeWindow := func() {
		if job != nil {
			job.cancel()
			job = nil
		}
		system.stopExport()
		result = exportResult{}
		window.Close()
		onClose()
	}
	actions := row()
	playButton = button("Play", func() {
		if err := system.playExport(result); err != nil {
			setStatus(fmt.Sprintf("Playback failed: %v", err))
		}
	})
	stopButton = button("Stop", system.stopExport)
	saveButton = button(exportSaveLabel, func() {
		message, err := saveExport(result)
		if err != nil {
			message = fmt.Sprintf("Save failed: %v", err)
		}
		setStatus(message)
	})
	actions.AddChild(playButton)
	actions.AddChild(stopButton)
	actions.AddChild(saveButton)
	actions.AddChild(button("Close", closeWindow))
	contents.AddChild(actions)

	var elapsed *widget.Text
	var lastPosition, lastDuration time.Duration
	elapsed = widget.NewText(
		widget.TextOpts.Text(previewTimeLabel(0, 0), face, color.White),
		widget.TextOpts.WidgetOpts(widget.WidgetOpts.OnUpdate(func(widget.HasWidget) {
			var duration time.Duration
			if len(result.data) != 0 {
				duration = result.duration
			}
			position := max(0, min(system.exportPosition(), duration))
			if duration >= time.Second {
				position = position.Truncate(time.Second)
			} else {
				position = position.Truncate(100 * time.Millisecond)
			}
			if position != lastPosition || duration != lastDuration {
				elapsed.Label = previewTimeLabel(position, duration)
				lastPosition, lastDuration = position, duration
			}
		})),
	)
	contents.AddChild(elapsed)
	refresh()

	window = widget.NewWindow(widget.WindowOpts.Contents(contents), widget.WindowOpts.TitleBar(title, 28),
		widget.WindowOpts.MinSize(450, 250), widget.WindowOpts.Modal(), widget.WindowOpts.Draggable())
	return window, closeWindow
}

func formatExportSize(bytes int) string {
	if bytes < 1000 {
		return fmt.Sprintf("%d B", bytes)
	}
	size := float64(bytes) / 1000
	units := [...]string{"kb", "mb", "gb"}
	unit := 0
	for size >= 999.95 && unit < len(units)-1 {
		size /= 1000
		unit++
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", size), ".0") + units[unit]
}

func previewTimeLabel(position, duration time.Duration) string {
	if duration == 0 {
		return "Preview: 0:00 / —"
	}
	if duration < time.Second {
		return fmt.Sprintf("Preview: 0:00.%d / 0:00.%d", position/(100*time.Millisecond), duration/(100*time.Millisecond))
	}
	clock := func(t time.Duration) string {
		seconds := t / time.Second
		return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
	}
	return "Preview: " + clock(position) + " / " + clock(duration)
}
