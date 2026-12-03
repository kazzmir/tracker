package main

import (
    "image/color"
    "image"
    "bytes"
    "hash/fnv"
    "math"
    _ "embed"
    "runtime"
    "log"
    "fmt"
    "time"
    "slices"
    "cmp"

    "github.com/kazzmir/tracker/common"
    "github.com/kazzmir/tracker/internal/audioexport"

    "github.com/hajimehoshi/ebiten/v2"
    "github.com/hajimehoshi/ebiten/v2/text/v2"
    "github.com/hajimehoshi/ebiten/v2/vector"
    "github.com/hajimehoshi/ebiten/v2/colorm"

    "github.com/ebitenui/ebitenui"
    "github.com/ebitenui/ebitenui/widget"
    ui_image "github.com/ebitenui/ebitenui/image"
)

//go:embed futura.ttf
var FuturaTTF []byte

type UIHooks struct {
    UpdateRow func(int)
    UpdateOrder func(int, int)
    UpdateSpeed func(int, int)
    LoadSong func()
    Pause func()
    RenderScopes func()
    UpdateSpectrum func(active bool, gain, elapsed float64)
    ToggleOscilloscopes func()
    ToggleMainView func()
    ExportOpen func() bool
    CloseExport func()
}
func loadFont(size float64) (text.Face, error) {
    source, err := text.NewGoTextFaceSource(bytes.NewReader(FuturaTTF))
    if err != nil {
        return nil, err
    }

    return &text.GoTextFace{
        Source: source,
        Size: size,
    }, nil
}

func lighten(col color.Color, amount int) color.Color {
    // FIXME
    return col
}

func makeNineImage(img *ebiten.Image, border int) *ui_image.NineSlice {
    width := img.Bounds().Dx()
    return ui_image.NewNineSliceSimple(img, border, width - border * 2)
}

func makeRoundedButtonImage(width int, height int, border int, col color.Color) *ebiten.Image {
    img := ebiten.NewImage(width, height)

    vector.DrawFilledRect(img, float32(border), 0, float32(width - border * 2), float32(height), col, true)
    vector.DrawFilledRect(img, 0, float32(border), float32(width), float32(height - border * 2), col, true)
    vector.DrawFilledCircle(img, float32(border), float32(border), float32(border), col, true)
    vector.DrawFilledCircle(img, float32(width-border), float32(border), float32(border), col, true)
    vector.DrawFilledCircle(img, float32(border), float32(height-border), float32(border), col, true)
    vector.DrawFilledCircle(img, float32(width-border), float32(height-border), float32(border), col, true)

    return img
}

func makeNineRoundedButtonImage(width int, height int, border int, col color.Color) *widget.ButtonImage {
    return &widget.ButtonImage{
        Idle: makeNineImage(makeRoundedButtonImage(width, height, border, col), border),
        Hover: makeNineImage(makeRoundedButtonImage(width, height, border, lighten(col, 50)), border),
        Pressed: makeNineImage(makeRoundedButtonImage(width, height, border, lighten(col, 20)), border),
    }
}

type UIPlayer interface {
    GetName() string
    GetCurrentOrder() int
    GetPattern() int
    GetSongLength() int
    GetSpeed() int
    GetBPM() int
    GetChannelCount() int
    GetPatternRowCount() int
    GetRowNoteInfo(channel int, row int) (common.NoteInfo, bool)
    GetChannelData(channel int, data []float32) int
    ToggleMuteChannel(channel int) bool
    IsStereo() bool
}

type SystemInterface interface {
    GetFiles() []string
    DoPause()
    PlaybackTime() (seconds int64, seeking bool)
    SkipTime(seconds int)
    GetSampleRate() int
    LoadSong(name string)
    GetGlobalVolume() int
    SetGlobalVolume(int)
    startExport(float64, audioexport.Format) (*exportJob, error)
    playExport(exportResult) error
    exportPosition() time.Duration
    stopExport()
}

func ptr[T any](v T) *T {
    return &v
}

func makeNoteView(player UIPlayer, face *text.Face) (UIHooks, *widget.Container) {
    _, faceHeight := text.Measure("A", *face, 0)

    container := widget.NewContainer(
        widget.ContainerOpts.Layout(widget.NewRowLayout(
            widget.RowLayoutOpts.Direction(widget.DirectionVertical),
            widget.RowLayoutOpts.Spacing(2),
        )),
    )

    var noteGraphics []*ebiten.Image

    for i := range player.GetChannelCount() {
        backgroundColor := color.NRGBA{R: 32, G: 32, B: 32, A: 255}
        if i % 2 == 0 {
            backgroundColor = color.NRGBA{R: 64, G: 64, B: 64, A: 255}
        }

        noteContainer := widget.NewContainer(
            widget.ContainerOpts.Layout(widget.NewRowLayout(
                widget.RowLayoutOpts.Direction(widget.DirectionHorizontal),
                widget.RowLayoutOpts.Spacing(3),
            )),
            widget.ContainerOpts.BackgroundImage(ui_image.NewNineSliceColor(backgroundColor)),
        )

        noteContainer.AddChild(widget.NewText(
            widget.TextOpts.Text(fmt.Sprintf("Channel %02d", i+1), face, color.White),
        ))

        graphics := ebiten.NewImage(500, int(faceHeight))

        noteGraphics = append(noteGraphics, graphics)

        noteGraphics := widget.NewGraphic(
            widget.GraphicOpts.Image(graphics),
        )

        noteContainer.AddChild(noteGraphics)

        container.AddChild(noteContainer)
    }

    noteColorCache := make(map[string]color.Color)

    noteColor := func(note common.NoteInfo) color.Color {
        cached, ok := noteColorCache[note.GetSampleName()]
        if ok {
            return cached
        }

        sample := note.GetSampleName()
        // get hash of sample name, then put into range 0-360 and get HSV color
        hash := fnv.New32a()
        hash.Write([]byte(sample))
        hashValue := hash.Sum32()
        hue := float64(hashValue % 360)

        var matrix colorm.ColorM
        matrix.ChangeHSV(hue / 360.0 * math.Pi * 2, 1.0, 1.0)
        out := matrix.Apply(color.RGBA{R: 255, A: 255})
        noteColorCache[sample] = out
        return out
    }

    uiHooks := UIHooks{
        UpdateRow: func(row int) {

            for channel := range noteGraphics {
                note, ok := player.GetRowNoteInfo(channel, row)
                if ok && note.GetNotePosition() > 0 {
                    // log.Printf("Update row %d channel %d note %v", row, channel, note.GetNotePosition())
                    noteGraphics[channel].Clear()
                    vector.DrawFilledCircle(noteGraphics[channel], float32(note.GetNotePosition() * 4), float32(faceHeight / 2), 4, noteColor(note), true)
                }
            }
        },
        UpdateOrder: func(order int, pattern int) {
        },
    }

    return uiHooks, container
}

func makeChannelView(player UIPlayer, face *text.Face) (UIHooks, *widget.Container) {
    channels := widget.NewContainer(
        widget.ContainerOpts.Layout(widget.NewRowLayout(
            widget.RowLayoutOpts.Direction(widget.DirectionHorizontal),
            widget.RowLayoutOpts.Spacing(8),
        )),
    )

    const rowSpacing = 2
    const trailingRows = 10
    const viewportHeight = 650

    rowNumbers := widget.NewContainer(
        widget.ContainerOpts.Layout(widget.NewRowLayout(
            widget.RowLayoutOpts.Direction(widget.DirectionVertical),
            widget.RowLayoutOpts.Spacing(rowSpacing),
        )),
    )

    var rowContainers [][]*widget.Container
    currentRowHighlight := -1
    var rowHeight int

    makeRow := func(label string, textColor color.Color) *widget.Container {
        container := widget.NewContainer(
            widget.ContainerOpts.Layout(widget.NewRowLayout(
                widget.RowLayoutOpts.Direction(widget.DirectionVertical),
            )),
        )
        container.AddChild(widget.NewText(
            widget.TextOpts.Position(widget.TextPositionCenter, widget.TextPositionCenter),
            widget.TextOpts.Text(label, face, textColor),
        ))
        return container
    }

    setupRowNumbers := func(rowCount int) {
        rowNumbers.RemoveChildren()
        rowContainers = make([][]*widget.Container, rowCount)
        currentRowHighlight = -1
        for i := range rowCount {
            textColor := color.RGBA{R: 255, G: 255, B: 255, A: 255}
            if (i + 1) % 4 == 0 {
                textColor = color.RGBA{R: 200, G: 200, B: 0, A: 255}
            }

            container := makeRow(fmt.Sprintf("%02X", i), textColor)
            rowContainers[i] = []*widget.Container{container}
            rowNumbers.AddChild(container)
            _, rowHeight = container.PreferredSize()
        }
        for range trailingRows {
            rowNumbers.AddChild(makeRow("-", color.White))
        }
    }

    makeRowScroller := func(content *widget.Container) *widget.ScrollContainer {
        return widget.NewScrollContainer(
            widget.ScrollContainerOpts.Content(content),
            widget.ScrollContainerOpts.StretchContentWidth(),
            widget.ScrollContainerOpts.WidgetOpts(
                widget.WidgetOpts.LayoutData(widget.RowLayoutData{
                    // FIXME: use a grid layout to automatically stretch the container
                    // row layout doesn't seem to stretch the container to the viewable area
                    MaxHeight: viewportHeight,
                }),
            ),
            widget.ScrollContainerOpts.Image(&widget.ScrollContainerImage{
                Idle: ui_image.NewNineSliceColor(color.NRGBA{R: 32, G: 32, B: 32, A: 255}),
                Mask: ui_image.NewNineSliceColor(color.NRGBA{R: 255, G: 255, B: 255, A: 255}),
            }),
        )
    }

    var scrollers []*widget.ScrollContainer

    rowNumberScroller := makeRowScroller(rowNumbers)
    scrollers = append(scrollers, rowNumberScroller)

    extraContainer := widget.NewContainer(
        widget.ContainerOpts.Layout(widget.NewRowLayout(
            widget.RowLayoutOpts.Direction(widget.DirectionVertical),
            widget.RowLayoutOpts.Spacing(2),
        )),
        widget.ContainerOpts.BackgroundImage(ui_image.NewNineSliceColor(color.NRGBA{R: 32, G: 32, B: 32, A: 255})),
    )
    extraContainer.AddChild(widget.NewText(
        widget.TextOpts.Text(" ", face, color.White),
    ))
    extraContainer.AddChild(rowNumberScroller)

    channels.AddChild(extraContainer)

    var channelColumn []*widget.Container
    for i := range player.GetChannelCount() {
        column := widget.NewContainer(
            widget.ContainerOpts.Layout(widget.NewRowLayout(
                widget.RowLayoutOpts.Direction(widget.DirectionVertical),
                widget.RowLayoutOpts.Spacing(2),
            )),
            widget.ContainerOpts.BackgroundImage(ui_image.NewNineSliceColor(color.NRGBA{R: 32, G: 32, B: 32, A: 255})),
        )

        var channelButton *widget.Button

        unmutedImage := &widget.ButtonImage{
            Idle: ui_image.NewNineSliceColor(color.NRGBA{R: 0x0f, G: 0x58, B: 0x70, A: 255}),
            // Pressed: ui_image.NewNineSliceColor(color.NRGBA{R: 0x1c, G: 0xb8, B: 0x9b, A: 255}),
            Pressed: ui_image.NewNineSliceColor(color.NRGBA{R: 0x92, G: 0x34, B: 0x14, A: 255}),
            Hover: ui_image.NewNineSliceColor(color.NRGBA{R: 0x1c, G: 0xb8, B: 0x9b, A: 255}),
            PressedHover: ui_image.NewNineSliceColor(color.NRGBA{R: 0xd6, G: 0x33, B: 0x15, A: 255}),
        }

        channelButton = widget.NewButton(
            widget.ButtonOpts.Image(unmutedImage),
            widget.ButtonOpts.Text(fmt.Sprintf("Channel %d", i+1), face, &widget.ButtonTextColor{
                Idle: color.White,
            }),
            widget.ButtonOpts.ToggleMode(),
            widget.ButtonOpts.ClickedHandler(func (args *widget.ButtonClickedEventArgs) {
                player.ToggleMuteChannel(i)
            }),
            widget.ButtonOpts.TextPadding(&widget.Insets{
                Left: 1,
                Top: 1,
                Bottom: 1,
                Right: 1,
            }),
        )

        column.AddChild(channelButton)

        background := color.NRGBA{R: 64, G: 64, B: 64, A: 255}
        if i % 2 == 0 {
            background = color.NRGBA{R: 96, G: 96, B: 96, A: 255}
        }

        data := widget.NewContainer(
            widget.ContainerOpts.Layout(widget.NewRowLayout(
                widget.RowLayoutOpts.Direction(widget.DirectionVertical),
                widget.RowLayoutOpts.Spacing(rowSpacing),
            )),
            widget.ContainerOpts.BackgroundImage(ui_image.NewNineSliceColor(background)),
        )

        scroller := makeRowScroller(data)
        scrollers = append(scrollers, scroller)

        column.AddChild(scroller)

        channelColumn = append(channelColumn, data)
        channels.AddChild(column)
    }

    setupChannels := func() {
        count := player.GetPatternRowCount()
        setupRowNumbers(count)
        for index, column := range channelColumn {
            column.RemoveChildren()
            for row := range count {
                label := "... .. ..."
                if note, ok := player.GetRowNoteInfo(index, row); ok {
                    name := note.GetName()
                    if name == "" {
                        name = "..."
                    }
                    label = fmt.Sprintf("%s %s %s", name, note.GetSampleName(), note.GetEffectName())
                }
                cell := makeRow(label, color.White)
                rowContainers[row] = append(rowContainers[row], cell)
                column.AddChild(cell)
            }
            for range trailingRows {
                column.AddChild(makeRow("-", color.White))
            }
        }
        for _, scroller := range scrollers {
            scroller.ScrollTop = 0
        }
    }

    setupChannels()
    _, contentHeight := rowNumbers.PreferredSize()

    uiHooks := UIHooks{
        UpdateRow: func(row int) {
            if row >= 0 && row < len(rowContainers) {
                pitch := rowHeight + rowSpacing
                for _, scroller := range scrollers {
                    height := scroller.ViewRect().Dy()
                    if height <= 0 {
                        height = viewportHeight
                    }
                    scrollable := max(1, contentHeight-height)
                    top := max(0, row-max(0, height/pitch/2)) * pitch
                    scroller.ScrollTop = min(1, float64(top)/float64(scrollable))
                }

                if currentRowHighlight >= 0 {
                    for _, container := range rowContainers[currentRowHighlight] {
                        container.SetBackgroundImage(nil)
                    }
                }
                currentRowHighlight = row
                for _, container := range rowContainers[row] {
                    container.SetBackgroundImage(ui_image.NewNineSliceColor(color.NRGBA{R: 255, G: 0, B: 0, A: 128}))
                }
            }
        },
        UpdateOrder: func(order int, pattern int) {
            setupChannels()
            _, contentHeight = rowNumbers.PreferredSize()
        },
    }

    return uiHooks, channels
}

// data is an array of float32 sample values representing the audio waveform, in stereo
func renderScope(img *ebiten.Image, data []float32, stereo bool) {
    if len(data) == 0 {
        return
    }

    positionIncrement := 1
    if stereo {
        positionIncrement = 2
    }

    img.Fill(color.Black)
    x := 0

    position := 0
    last_x := 0
    last_y := img.Bounds().Dy() / 2 + int(data[position] * float32(img.Bounds().Dy() / 2))

    x += 1
    position += positionIncrement

    for x < img.Bounds().Dx() && position < len(data) {
        sample := data[position]

        new_y := img.Bounds().Dy() / 2 + int(sample * float32(img.Bounds().Dy() / 2))

        vector.StrokeLine(img, float32(last_x), float32(last_y), float32(x), float32(new_y), 1, color.White, true)
        last_x = x
        last_y = new_y

        x += 1
        position += positionIncrement
    }
}

func makeUI(player UIPlayer, system SystemInterface) (*ebitenui.UI, UIHooks) {
    face, _ := loadFont(19)

    ui := ebitenui.UI{
    }

    buttonImage := &widget.ButtonImage{
        Idle: ui_image.NewNineSliceColor(color.NRGBA{R: 0x0f, G: 0x58, B: 0x70, A: 255}),
        Pressed: ui_image.NewNineSliceColor(color.NRGBA{R: 0x1c, G: 0xb8, B: 0x9b, A: 255}),
        Hover: ui_image.NewNineSliceColor(color.NRGBA{R: 0x1c, G: 0xb8, B: 0x9b, A: 255}),
    }

    windowActive := false
    var closeExport func()
    makeLoadWindow := func() *widget.Window {
        var window *widget.Window
        windowContainer := widget.NewContainer(
            widget.ContainerOpts.Layout(widget.NewGridLayout(
                widget.GridLayoutOpts.Columns(1),
                widget.GridLayoutOpts.DefaultStretch(true, true),
                widget.GridLayoutOpts.Stretch([]bool{true, false}, []bool{true, false}),
            )),
            widget.ContainerOpts.BackgroundImage(ui_image.NewNineSliceColor(color.NRGBA{R: 0x0e, G: 0x4f, B: 0x65, A: 240})),
        )

        titleContainer := widget.NewContainer(
            widget.ContainerOpts.BackgroundImage(ui_image.NewNineSliceColor(color.NRGBA{R: 0x0f, G: 0x58, B: 0x70, A: 255})),
            widget.ContainerOpts.Layout(widget.NewAnchorLayout()),
        )

        titleContainer.AddChild(widget.NewText(
            widget.TextOpts.Text("Load Song", &face, color.White),
            widget.TextOpts.WidgetOpts(widget.WidgetOpts.LayoutData(widget.AnchorLayoutData{
                HorizontalPosition: widget.AnchorLayoutPositionCenter,
                VerticalPosition: widget.AnchorLayoutPositionCenter,
            })),
        ))

        files := system.GetFiles()
        slices.SortedFunc(slices.Values(files), cmp.Compare)

        var entries []any
        for _, file := range files {
            entries = append(entries, file)
        }

        fileList := widget.NewList(
            widget.ListOpts.Entries(entries),
            widget.ListOpts.ScrollContainerImage(&widget.ScrollContainerImage{
                    Idle: ui_image.NewNineSliceColor(color.NRGBA{R: 32, G: 32, B: 32, A: 200}),
                    Mask: ui_image.NewNineSliceColor(color.NRGBA{R: 255, G: 255, B: 255, A: 200}),
                    Disabled: ui_image.NewNineSliceColor(color.NRGBA{R: 64, G: 64, B: 64, A: 255}),
            }),
            widget.ListOpts.HideHorizontalSlider(),
            widget.ListOpts.EntryFontFace(&face),
            widget.ListOpts.SliderParams(&widget.SliderParams{
                TrackImage: &widget.SliderTrackImage{
                    Idle: ui_image.NewNineSliceColor(color.NRGBA{R: 32, G: 32, B: 32, A: 255}),
                    Hover: ui_image.NewNineSliceColor(color.NRGBA{R: 64, G: 64, B: 64, A: 255}),
                },
                HandleImage: &widget.ButtonImage{
                    Idle: ui_image.NewNineSliceColor(color.NRGBA{R: 0x70, G: 0x28, B: 0x0f, A: 255}),
                    Hover: ui_image.NewNineSliceColor(color.NRGBA{R: 0x92, G: 0x34, B: 0x14, A: 255}),
                    Pressed: ui_image.NewNineSliceColor(color.NRGBA{R: 0xc8, G: 0x47, B: 0x1b, A: 255}),
                },
                MinHandleSize: ptr(20),
                TrackPadding: widget.NewInsetsSimple(2),
            }),
            widget.ListOpts.EntryColor(&widget.ListEntryColor{
                Selected: color.NRGBA{R: 255, G: 255, B: 0, A: 255},
                Unselected: color.White,
                FocusedBackground: color.NRGBA{R: 0x1c, G: 0xb8, B: 0x9b, A: 255},
                // SelectedBackground: color.NRGBA{R: 0x1c, G: 0xb8, B: 0x9b, A: 255},
                SelectedFocusedBackground: color.NRGBA{R: 0x1c, G: 0xb8, B: 0x9b, A: 255},
                SelectingFocusedBackground: color.NRGBA{R: 0x1c, G: 0xb8, B: 0x9b, A: 255},
            }),
            widget.ListOpts.EntryLabelFunc(func (e interface{}) string {
                return e.(string)
            }),
            widget.ListOpts.EntryTextPadding(widget.NewInsetsSimple(2)),
            widget.ListOpts.EntryTextPosition(widget.TextPositionStart, widget.TextPositionCenter),
            widget.ListOpts.EntrySelectedHandler(func (args *widget.ListEntrySelectedEventArgs) {
                entry := args.Entry.(string)
                log.Printf("Selected entry: %s", entry)
            }),
        )

        windowContainer.AddChild(fileList)

        buttonRow := widget.NewContainer(
            widget.ContainerOpts.Layout(widget.NewRowLayout(
                widget.RowLayoutOpts.Direction(widget.DirectionHorizontal),
                widget.RowLayoutOpts.Spacing(10),
                widget.RowLayoutOpts.Padding(&widget.Insets{
                    Left: 40,
                }),
            )),
        )

        closeButton := widget.NewButton(
            widget.ButtonOpts.Image(buttonImage),
            widget.ButtonOpts.Text("Close", &face, &widget.ButtonTextColor{
                Idle: color.White,
            }),
            widget.ButtonOpts.ClickedHandler(func (args *widget.ButtonClickedEventArgs) {
                windowActive = false
                window.Close()
            }),
            widget.ButtonOpts.TextPadding(&widget.Insets{
                Left: 50,
                Top: 5,
                Bottom: 5,
                Right: 50,
            }),
        )

        loadButton := widget.NewButton(
            widget.ButtonOpts.Image(buttonImage),
            widget.ButtonOpts.Text("Load", &face, &widget.ButtonTextColor{
                Idle: color.White,
            }),
            widget.ButtonOpts.ClickedHandler(func (args *widget.ButtonClickedEventArgs) {
                windowActive = false
                window.Close()

                selected := fileList.SelectedEntry()
                if selected != nil {
                    log.Printf("Do load song: %v", selected)
                    system.LoadSong(selected.(string))
                }

            }),
            widget.ButtonOpts.TextPadding(&widget.Insets{
                Left: 50,
                Top: 5,
                Right: 50,
                Bottom: 5,
            }),
        )

        buttonRow.AddChild(loadButton)
        buttonRow.AddChild(closeButton)

        windowContainer.AddChild(buttonRow)

        window = widget.NewWindow(
            widget.WindowOpts.Contents(windowContainer),
            widget.WindowOpts.TitleBar(titleContainer, 25),
            widget.WindowOpts.MinSize(350, 200),
            // widget.WindowOpts.MaxSize(400, 700),
            widget.WindowOpts.Draggable(),
            widget.WindowOpts.Resizeable(),
        )

        return window
    }

    var pauseWindow *widget.Window

    makePauseWindow := func() *widget.Window {
        paused := widget.NewContainer(
            widget.ContainerOpts.Layout(widget.NewAnchorLayout()),
            widget.ContainerOpts.BackgroundImage(ui_image.NewNineSliceColor(color.NRGBA{R: 0xa0, G: 0x0, B: 0x0, A: 200})),
        )

        paused.AddChild(widget.NewText(
            widget.TextOpts.Text("Paused", &face, color.White),
            widget.TextOpts.WidgetOpts(widget.WidgetOpts.LayoutData(widget.AnchorLayoutData{
                HorizontalPosition: widget.AnchorLayoutPositionCenter,
                VerticalPosition: widget.AnchorLayoutPositionCenter,
            })),
        ))

        window := widget.NewWindow(
            widget.WindowOpts.Contents(paused),
        )

        return window
    }

    doPause := func() {
        if !windowActive {
            pauseWindow = makePauseWindow()
            pauseWindow.SetLocation(image.Rect(200, 180, 400, 180 + 100))
            ui.AddWindow(pauseWindow)
            windowActive = true
            system.DoPause()
        } else if pauseWindow != nil {
            pauseWindow.Close()
            pauseWindow = nil
            windowActive = false
            system.DoPause()
        }
    }

    rootContainer := widget.NewContainer(
        widget.ContainerOpts.Layout(widget.NewRowLayout(
            widget.RowLayoutOpts.Direction(widget.DirectionVertical),
            widget.RowLayoutOpts.Spacing(2),
            // widget.RowLayoutOpts.Padding(widget.Insets{Top: 0, Bottom: 0}),
        )),
        widget.ContainerOpts.BackgroundImage(ui_image.NewNineSliceColor(color.NRGBA{R: 32, G: 32, B: 32, A: 255})),
    )

    topContainer := widget.NewContainer(
        widget.ContainerOpts.Layout(widget.NewGridLayout(
            widget.GridLayoutOpts.Columns(3),
            widget.GridLayoutOpts.DefaultStretch(true, true),
            widget.GridLayoutOpts.Stretch([]bool{true, false, true}, []bool{true, false}),
        )),
        widget.ContainerOpts.WidgetOpts(
            widget.WidgetOpts.LayoutData(widget.RowLayoutData{
                Stretch: true,
            }),
        ),
    )

    // put info stuff here
    infoContainer := widget.NewContainer(
        widget.ContainerOpts.Layout(widget.NewRowLayout(
            widget.RowLayoutOpts.Direction(widget.DirectionVertical),
            widget.RowLayoutOpts.Spacing(1),
        )),
        widget.ContainerOpts.BackgroundImage(ui_image.NewNineSliceColor(color.NRGBA{R: 64, G: 64, B: 64, A: 255})),
    )

    infoContainer.AddChild(widget.NewText(
        widget.TextOpts.Text(fmt.Sprintf("Song name: %s", player.GetName()), &face, color.White),
    ))

    orderText := widget.NewText(
        widget.TextOpts.Text(fmt.Sprintf("Order: %v/%v", player.GetCurrentOrder(), player.GetSongLength()), &face, color.White),
    )

    patternText := widget.NewText(
        widget.TextOpts.Text(fmt.Sprintf("Pattern: %d", player.GetPattern()), &face, color.White),
    )

    speedText := widget.NewText(
        widget.TextOpts.Text(fmt.Sprintf("Speed: %d BPM: %d", player.GetSpeed(), player.GetBPM()), &face, color.White),
    )

    var timerText *widget.Text
    var lastSeconds int64
    var wasSeeking bool
    timerText = widget.NewText(
        widget.TextOpts.Text("Time: 0:00", &face, color.White),
        widget.TextOpts.WidgetOpts(widget.WidgetOpts.OnUpdate(func(widget.HasWidget) {
            seconds, seeking := system.PlaybackTime()
            if seconds == lastSeconds && seeking == wasSeeking {
                return
            }
            title := "Time"
            if seeking {
                title = "Seeking"
            }
            timerText.Label = fmt.Sprintf("%s: %d:%02d", title, seconds/60, seconds%60)
            lastSeconds, wasSeeking = seconds, seeking
        })),
    )

    infoContainer.AddChild(orderText)
    infoContainer.AddChild(patternText)
    infoContainer.AddChild(speedText)
    infoContainer.AddChild(timerText)
    infoContainer.AddChild(makeSkipControls(player, system, &face, buttonImage))

    rootContainer.AddChild(topContainer)

    topContainer.AddChild(infoContainer)

    controlsContainer := widget.NewContainer(
        widget.ContainerOpts.Layout(widget.NewRowLayout(
            widget.RowLayoutOpts.Direction(widget.DirectionVertical),
            widget.RowLayoutOpts.Spacing(2),
        )),
        widget.ContainerOpts.BackgroundImage(ui_image.NewNineSliceColor(color.NRGBA{R: 64, G: 64, B: 64, A: 255})),
    )

    volumeLabel := widget.NewText(
        widget.TextOpts.Text(fmt.Sprintf("Volume %v", system.GetGlobalVolume()), &face, color.White),
    )

    controlsContainer.AddChild(volumeLabel)

    volumeSlider := widget.NewSlider(
        widget.SliderOpts.Orientation(widget.DirectionHorizontal),
        widget.SliderOpts.MinMax(0, 100),
        widget.SliderOpts.TabOrder(-1),
        widget.SliderOpts.WidgetOpts(
            widget.WidgetOpts.LayoutData(widget.RowLayoutData{
                Stretch: true,
            }),
            widget.WidgetOpts.MinSize(150, 20),
        ),
        widget.SliderOpts.InitialCurrent(system.GetGlobalVolume()),
        widget.SliderOpts.Images(
            &widget.SliderTrackImage{
                Idle: ui_image.NewNineSliceColor(color.NRGBA{R: 32, G: 32, B: 32, A: 255}),
                Hover: ui_image.NewNineSliceColor(color.NRGBA{R: 32, G: 32, B: 32, A: 255}),
            },
            &widget.ButtonImage{
                Idle: ui_image.NewNineSliceColor(color.NRGBA{R: 0x70, G: 0x28, B: 0x0f, A: 255}),
                Hover: ui_image.NewNineSliceColor(color.NRGBA{R: 0x92, G: 0x34, B: 0x14, A: 255}),
                Pressed: ui_image.NewNineSliceColor(color.NRGBA{R: 0xc8, G: 0x47, B: 0x1b, A: 255}),
            },
        ),
        widget.SliderOpts.FixedHandleSize(10),
        widget.SliderOpts.TrackOffset(0),
        widget.SliderOpts.PageSizeFunc(func() int {
            return 10
        }),
        widget.SliderOpts.ChangedHandler(func (args *widget.SliderChangedEventArgs) {
            volumeLabel.Label = fmt.Sprintf("Volume %v", system.GetGlobalVolume())
            system.SetGlobalVolume(args.Current)
        }),
    )

    controlsContainer.AddChild(volumeSlider)

    topContainer.AddChild(controlsContainer)

    showLoadWindow := func() {
        if !windowActive {
            log.Printf("Load new song")

            window := makeLoadWindow()
            window.SetLocation(image.Rect(80, 20, 500, 500))

            ui.AddWindow(window)
            windowActive = true
        }
    }

    moreInfoContainer := widget.NewContainer(
        widget.ContainerOpts.Layout(widget.NewRowLayout(
            widget.RowLayoutOpts.Direction(widget.DirectionVertical),
            widget.RowLayoutOpts.Spacing(1),
        )),
        widget.ContainerOpts.WidgetOpts(
            widget.WidgetOpts.LayoutData(widget.AnchorLayoutData{
                HorizontalPosition: widget.AnchorLayoutPositionEnd,
            }),
        ),
        widget.ContainerOpts.BackgroundImage(ui_image.NewNineSliceColor(color.NRGBA{R: 64, G: 64, B: 64, A: 255})),
    )
    moreInfoContainer.AddChild(widget.NewButton(
        widget.ButtonOpts.Image(buttonImage),
        widget.ButtonOpts.Text("(L)oad Song", &face, &widget.ButtonTextColor{
            Idle: color.White,
        }),
        widget.ButtonOpts.TabOrder(-1),
        widget.ButtonOpts.ClickedHandler(func (args *widget.ButtonClickedEventArgs) {
            showLoadWindow()
        }),
        widget.ButtonOpts.TextPadding(&widget.Insets{
            Left: 10,
            Top: 5,
            Bottom: 5,
            Right: 10,
        }),
    ))

    moreInfoContainer.AddChild(widget.NewButton(
        widget.ButtonOpts.Image(buttonImage),
        widget.ButtonOpts.Text("(P)ause/Unpause", &face, &widget.ButtonTextColor{
            Idle: color.White,
        }),
        widget.ButtonOpts.TabOrder(-1),
        widget.ButtonOpts.ClickedHandler(func (args *widget.ButtonClickedEventArgs) {
            doPause()
        }),
        widget.ButtonOpts.TextPadding(&widget.Insets{
            Left: 10,
            Top: 5,
            Bottom: 5,
            Right: 10,
        }),
    ))

    moreInfoContainer.AddChild(widget.NewButton(
        widget.ButtonOpts.Image(buttonImage),
        widget.ButtonOpts.Text("Export Audio", &face, &widget.ButtonTextColor{Idle: color.White}),
        widget.ButtonOpts.TabOrder(-1),
        widget.ButtonOpts.TextPadding(&widget.Insets{Left: 10, Top: 5, Bottom: 5, Right: 10}),
        widget.ButtonOpts.ClickedHandler(func (*widget.ButtonClickedEventArgs) {
            if closeExport != nil || (windowActive && pauseWindow == nil) {
                return
            }
            window, closeWindow := makeExportWindow(system, &face, buttonImage, func() {
                windowActive = pauseWindow != nil
                closeExport = nil
            })
            closeExport = closeWindow
            windowActive = true
            window.SetLocation(image.Rect(80, 35, 530, 265))
            ui.AddWindow(window)
        }),
    ))

    oscilloscopes := widget.NewContainer(
        widget.ContainerOpts.Layout(widget.NewRowLayout(
            widget.RowLayoutOpts.Direction(widget.DirectionHorizontal),
            widget.RowLayoutOpts.Spacing(8),
        )),
    )

    updateScopes := func() {}

    setupOscilloscopes := func() {
        var scopes []*ebiten.Image

        scopeSize := 100
        for range player.GetChannelCount() {

            scope := ebiten.NewImage(scopeSize, 50)
            scope.Fill(color.RGBA{R: 0, G: 0, B: 0, A: 255})
            oscilloscopes.AddChild(widget.NewGraphic(
                widget.GraphicOpts.Image(scope),
            ))

            scopes = append(scopes, scope)
        }

        scopeData := make([]float32, scopeSize * 2)
        updateScopes = func() {
            for n := range player.GetChannelCount() {
                data := player.GetChannelData(n, scopeData)
                renderScope(scopes[n], scopeData[0:data], player.IsStereo())
            }
        }
    }

    showOscilloscopes := true
    if runtime.GOOS == "js" {
        // don't show oscilloscopes in the browser
        showOscilloscopes = false
    }
    toggleOscilloscopes := func() {
        showOscilloscopes = !showOscilloscopes
        if showOscilloscopes {
            setupOscilloscopes()
        } else {
            oscilloscopes.RemoveChildren()
            updateScopes = func() {
            }
        }
    }

    if showOscilloscopes {
        setupOscilloscopes()
    }

    moreInfoContainer.AddChild(widget.NewButton(
        widget.ButtonOpts.Image(buttonImage),
        widget.ButtonOpts.Text("(T)oggle oscilloscopes", &face, &widget.ButtonTextColor{
            Idle: color.White,
        }),
        widget.ButtonOpts.TabOrder(-1),
        widget.ButtonOpts.ClickedHandler(func (args *widget.ButtonClickedEventArgs) {
            toggleOscilloscopes()
        }),
        widget.ButtonOpts.TextPadding(&widget.Insets{
            Left: 10,
            Top: 5,
            Bottom: 5,
            Right: 10,
        }),
    ))


    moreInfoContainer.AddChild(widget.NewText(
        widget.TextOpts.Text("Tracker by Jon Rafkind", &face, color.White),
    ))

    moreInfoAnchor := widget.NewContainer(
        widget.ContainerOpts.Layout(widget.NewAnchorLayout()),
        widget.ContainerOpts.BackgroundImage(ui_image.NewNineSliceColor(color.NRGBA{R: 64, G: 64, B: 64, A: 255})),
    )

    moreInfoAnchor.AddChild(moreInfoContainer)

    topContainer.AddChild(moreInfoAnchor)

    var updateSpectrum func(bool, float64, float64)
    drawSpectrum := func() {}
    if source, ok := player.(spectrumSource); ok && player.GetChannelCount() > 0 {
        rate := system.GetSampleRate()
        spectrum := newSpectrum(rate)
        image := ebiten.NewImage(spectrumWidth, spectrumHeight)
        panel := widget.NewContainer(widget.ContainerOpts.Layout(widget.NewRowLayout(
            widget.RowLayoutOpts.Direction(widget.DirectionVertical),
        )))
        low := spectrum.edges[0] * rate / spectrumSize
        high := float64(spectrum.edges[spectrumBars] * rate) / spectrumSize / 1000
        label := fmt.Sprintf("Frequency spectrum  ·  %d Hz – %.0f kHz", low, high)
        panel.AddChild(widget.NewText(widget.TextOpts.Text(label, &face, color.White)))
        panel.AddChild(widget.NewGraphic(widget.GraphicOpts.Image(image)))
        rootContainer.AddChild(panel)
        updateSpectrum = func(active bool, gain, elapsed float64) {
            if active {
                spectrum.update(source, gain, elapsed)
            } else {
                spectrum.update(nil, 0, elapsed)
            }
        }
        drawSpectrum = func() { spectrum.draw(image) }
    }
    rootContainer.AddChild(oscilloscopes)

    mainView := widget.NewContainer(
        widget.ContainerOpts.Layout(widget.NewRowLayout()),
    )

    channelHooks, channelUI := makeChannelView(player, &face)
    mainView.AddChild(channelUI)

    noteHooks, noteUI := makeNoteView(player, &face)
    // mainView.AddChild(noteUI)

    currentHooks := &channelHooks

    changeMainView := func() {
        mainView.RemoveChildren()

        if currentHooks == &channelHooks {
            mainView.AddChild(noteUI)
            currentHooks = &noteHooks
        } else {
            mainView.AddChild(channelUI)
            currentHooks = &channelHooks
        }
    }

    rootContainer.AddChild(mainView)

    // rootContainer.AddChild(channels)

    ui.Container = rootContainer

    uiHooks := UIHooks{
        UpdateRow: func(row int) {
            channelHooks.UpdateRow(row)
            noteHooks.UpdateRow(row)
            // currentHooks.UpdateRow(row)
        },
        UpdateOrder: func(order int, pattern int) {
            channelHooks.UpdateOrder(order, pattern)
            noteHooks.UpdateOrder(order, pattern)
            // currentHooks.UpdateOrder(order, pattern)

            orderText.Label = fmt.Sprintf("Order: %v/%v", order, player.GetSongLength())
            patternText.Label = fmt.Sprintf("Pattern: %d", pattern)
        },
        UpdateSpeed: func(speed int, bpm int) {
            speedText.Label = fmt.Sprintf("Speed: %d BPM: %d", speed, bpm)
        },
        LoadSong: func() {
            showLoadWindow()
        },
        Pause: func() {
            doPause()
        },
        ToggleOscilloscopes: func() {
            toggleOscilloscopes()
        },
        RenderScopes: func() {
            updateScopes()
            drawSpectrum()
        },
        UpdateSpectrum: updateSpectrum,
        ToggleMainView: changeMainView,
        ExportOpen: func() bool { return closeExport != nil },
        CloseExport: func() {
            if closeExport != nil {
                closeExport()
            }
        },
    }

    uiHooks.UpdateRow(0)

    return &ui, uiHooks
}

func makeDummyUI() *ebitenui.UI {
    rootContainer := widget.NewContainer(
        widget.ContainerOpts.Layout(widget.NewRowLayout(
            widget.RowLayoutOpts.Direction(widget.DirectionVertical),
            widget.RowLayoutOpts.Spacing(2),
            // widget.RowLayoutOpts.Padding(widget.Insets{Top: 0, Bottom: 0}),
        )),
        widget.ContainerOpts.BackgroundImage(ui_image.NewNineSliceColor(color.NRGBA{R: 32, G: 32, B: 32, A: 255})),
    )

    return &ebitenui.UI{
        Container: rootContainer,
    }
}
