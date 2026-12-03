package main

import (
	"image/color"
	"strconv"

	"github.com/ebitenui/ebitenui/widget"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

func skipIcon(face *text.Face, seconds int) *ebiten.Image {
	icon := ebiten.NewImage(48, 28)
	back := seconds < 0
	if back {
		seconds = -seconds
	}
	var arrows vector.Path
	for _, offset := range []float32{0, 6} {
		base, tip := 31+offset, 38+offset
		if back {
			base, tip = 11+offset, 4+offset
		}
		arrows.MoveTo(base, 8)
		arrows.LineTo(tip, 14)
		arrows.LineTo(base, 20)
		arrows.Close()
	}
	vector.FillPath(icon, &arrows, nil, &vector.DrawPathOptions{AntiAlias: true})
	options := &text.DrawOptions{}
	options.PrimaryAlign = text.AlignCenter
	options.SecondaryAlign = text.AlignCenter
	textLeft := 15.0
	if back {
		textLeft = 33
	}
	options.GeoM.Translate(textLeft, 14)
	options.ColorScale.ScaleWithColor(color.White)
	text.Draw(icon, strconv.Itoa(seconds), *face, options)
	return icon
}

func makeSkipControls(player UIPlayer, system SystemInterface, face *text.Face, image *widget.ButtonImage) *widget.Container {
	controls := widget.NewContainer(widget.ContainerOpts.Layout(widget.NewRowLayout(widget.RowLayoutOpts.Spacing(3))))
	for _, seconds := range []int{-60, -30, -10, -5, 5, 10, 30, 60} {
		controls.AddChild(widget.NewButton(
			widget.ButtonOpts.Image(image),
			widget.ButtonOpts.Graphic(&widget.GraphicImage{Idle: skipIcon(face, seconds)}),
			widget.ButtonOpts.TabOrder(-1),
			widget.ButtonOpts.WidgetOpts(widget.WidgetOpts.OnUpdate(func(button widget.HasWidget) {
				_, seeking := system.PlaybackTime()
				button.GetWidget().Disabled = seeking || player.GetSongLength() == 0
			})),
			widget.ButtonOpts.ClickedHandler(func(*widget.ButtonClickedEventArgs) { system.SkipTime(seconds) }),
		))
	}
	return controls
}
