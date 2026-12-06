package image

import "github.com/hajimehoshi/ebiten/v2"

// BufferedImage is a wrapper for an Ebiten Image that helps with caching the Image.
// As long as Width and Height stay the same, no new Image will be created.
type BufferedImage struct {
	Width  int
	Height int

	image *ebiten.Image
}

// MaskedRenderBuffer is a helper to draw images using a mask.
type MaskedRenderBuffer struct {
	renderBuf *ebiten.Image
	maskedBuf *ebiten.Image
}

// DrawFunc is a function that draws something into buf.
type DrawFunc func(buf *ebiten.Image)

// Image returns the internal Ebiten Image. If b.Width or b.Height have changed, a new Image
// will be created and returned, otherwise the cached Image will be returned.
func (b *BufferedImage) Image() *ebiten.Image {
	w, h := -1, -1
	if b.image != nil {
		w, h = b.image.Bounds().Dx(), b.image.Bounds().Dy()
	}

	if b.image == nil || b.Width != w || b.Height != h {
		b.image = ebiten.NewImage(b.Width, b.Height)
	}

	return b.image
}

// NewMaskedRenderBuffer returns a new MaskedRenderBuffer.
func NewMaskedRenderBuffer() *MaskedRenderBuffer {
	return &MaskedRenderBuffer{}
}

// Draw calls d to draw onto screen, using the mask drawn by dm. The buffer images passed
// to d and dm use the same bounds as screen, including its coordinate origin.
func (m *MaskedRenderBuffer) Draw(screen *ebiten.Image, d DrawFunc, dm DrawFunc) {
	bounds := screen.Bounds()
	if bounds.Empty() {
		return
	}
	if m.renderBuf == nil || m.renderBuf.Bounds() != bounds {
		if m.renderBuf != nil {
			m.renderBuf.Deallocate()
			m.maskedBuf.Deallocate()
		}
		m.renderBuf = ebiten.NewImageWithOptions(bounds, nil)
		m.maskedBuf = ebiten.NewImageWithOptions(bounds, nil)
	}
	m.renderBuf.Clear()
	m.maskedBuf.Clear()

	d(m.renderBuf)
	dm(m.maskedBuf)

	var opts ebiten.DrawImageOptions
	opts.GeoM.Translate(float64(bounds.Min.X), float64(bounds.Min.Y))
	opts.CompositeMode = ebiten.CompositeModeSourceIn
	m.maskedBuf.DrawImage(m.renderBuf, &opts)
	opts.CompositeMode = ebiten.CompositeModeSourceOver
	screen.DrawImage(m.maskedBuf, &opts)
}
