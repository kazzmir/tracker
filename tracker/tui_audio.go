//go:build !js

package main

import (
	"encoding/binary"
	"io"
	"math"

	"github.com/kazzmir/tracker/common"
)

const stereoFrameBytes = 8 // Two little-endian float32 samples.

// tuiPCM advances playback when Oto asks for audio, independently of redraws.
// Its channel readers and mix buffers are owned by the audio reader goroutine.
type tuiPCM struct {
	render   func(frames int)
	channels []io.Reader
	recent   *common.AudioBuffer
	mix      []float32
	scratch  []byte
	pcm      []byte
	pending  []byte
}

func newTUIPCM(rate int, render func(int), channels []io.Reader) *tuiPCM {
	// Synthesize in chunks of at most 10 ms, even for a large device buffer.
	frames := max(1, rate/100)
	return &tuiPCM{
		render: render, channels: channels,
		recent:  common.MakeAudioBuffer(2 * spectrumSize),
		mix:     make([]float32, 2*frames),
		scratch: make([]byte, frames*stereoFrameBytes),
		pcm:     make([]byte, frames*stereoFrameBytes),
	}
}

func (pcm *tuiPCM) Read(dst []byte) (int, error) {
	written := 0
	for written < len(dst) {
		if len(pcm.pending) == 0 {
			frames := min(len(pcm.mix)/2, (len(dst)-written+stereoFrameBytes-1)/stereoFrameBytes)
			if err := pcm.renderChunk(frames); err != nil {
				return written, err
			}
		}
		n := copy(dst[written:], pcm.pending)
		pcm.pending = pcm.pending[n:]
		written += n
	}
	return written, nil
}

func (pcm *tuiPCM) renderChunk(frames int) error {
	pcm.render(frames)
	mix := pcm.mix[:2*frames]
	clear(mix)
	for _, channel := range pcm.channels {
		n, err := channel.Read(pcm.scratch[:frames*stereoFrameBytes])
		if err != nil {
			return err
		}
		for i := range n / 4 {
			mix[i] += math.Float32frombits(binary.LittleEndian.Uint32(pcm.scratch[i*4:]))
		}
	}
	pcm.recent.Lock()
	for i, sample := range mix {
		binary.LittleEndian.PutUint32(pcm.pcm[i*4:], math.Float32bits(sample))
		pcm.recent.UnsafeWrite(sample)
	}
	pcm.recent.Unlock()
	pcm.pending = pcm.pcm[:frames*stereoFrameBytes]
	return nil
}

// The spectrum uses a snapshot of the mixed stereo stream, not the live player.
func (pcm *tuiPCM) GetChannelCount() int { return 1 }

func (pcm *tuiPCM) GetSpectrumChannel(_ int, dst []float32) int {
	return pcm.recent.PeekLatest(dst[:len(dst)&^1])
}
