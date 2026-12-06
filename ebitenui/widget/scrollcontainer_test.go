package widget

import (
	"image"
	"image/color"
	"testing"

	uiimage "github.com/ebitenui/ebitenui/image"
	"github.com/hajimehoshi/ebiten/v2"
)

type scrollRenderTarget struct {
	*Container
	bounds []image.Rectangle
}

func (c *scrollRenderTarget) Render(screen *ebiten.Image) {
	c.bounds = append(c.bounds, screen.Bounds())
}

func TestScrollContainerRectangularClip(t *testing.T) {
	content := &scrollRenderTarget{Container: NewContainer()}
	scroller := NewScrollContainer(
		ScrollContainerOpts.Content(content),
		ScrollContainerOpts.Padding(NewInsetsSimple(2)),
		ScrollContainerOpts.Image(&ScrollContainerImage{Idle: uiimage.NewNineSliceColor(color.Black)}),
	)
	scroller.Validate()
	screen := ebiten.NewImage(64, 64)
	defer screen.Deallocate()

	scroller.SetLocation(image.Rect(10, 20, 80, 60))
	scroller.Render(screen)
	want := image.Rect(12, 22, 64, 58)
	if len(content.bounds) != 1 || content.bounds[0] != want {
		t.Fatalf("content render bounds = %v, want [%v]", content.bounds, want)
	}

	scroller.SetLocation(image.Rect(10, 70, 80, 100))
	scroller.Render(screen)
	if len(content.bounds) != 1 {
		t.Fatal("content rendered with a fully clipped viewport")
	}
}
