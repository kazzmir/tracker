// Package audioexport encodes little-endian stereo float32 tracker PCM.
package audioexport

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"runtime"
	"time"

	shine "github.com/braheezy/shine-mp3/pkg/mp3"
	"github.com/gen2brain/vorbis"
)

// At 48 kHz, Shine's 128 kbps MP3 frames are 384 bytes, exactly aligned
// with its 32-bit output buffer.
const SampleRate = 48000

const blockFrames = 1152 // PCM frames per MP3 frame at 48 kHz

type Format string

const (
	MP3 Format = "mp3"
	Ogg Format = "ogg"
)

const (
	MinMinutes = 0.01
	MaxMinutes = 1000
)

// A long export can exceed a 32-bit frame count (including on WebAssembly).
func FramesForMinutes(minutes float64) (int64, error) {
	if !(minutes >= MinMinutes && minutes <= MaxMinutes) {
		return 0, fmt.Errorf("enter %g to %d minutes", MinMinutes, MaxMinutes)
	}
	return int64(math.Round(minutes * 60 * SampleRate)), nil
}

// Encode renders up to frames PCM frames, padding the last MP3 frame if
// necessary. On cancellation it returns any finalized audio, the number of PCM
// frames encoded, and the context error. Progress receives the frame count.
func Encode(ctx context.Context, pcm io.Reader, format Format, frames int64, volume float32, progress func(int64)) ([]byte, int64, error) {
	if frames <= 0 || frames > MaxMinutes*60*SampleRate {
		return nil, 0, fmt.Errorf("invalid export duration")
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	var out bytes.Buffer
	var mp3 *shine.Encoder
	var ogg *vorbis.Writer
	switch format {
	case MP3:
		mp3 = shine.NewEncoder(SampleRate, 2)
	case Ogg:
		var err error
		ogg, err = vorbis.NewWriter(&out, vorbis.Options{SampleRate: SampleRate, Channels: 2, Quality: 4})
		if err != nil {
			return nil, 0, err
		}
	default:
		return nil, 0, fmt.Errorf("unsupported export format %q", format)
	}

	var raw [blockFrames * 8]byte
	var floats [blockFrames * 2]float32
	var ints [blockFrames * 2]int16
	lastYield := time.Now()
	var done int64
	for done < frames && ctx.Err() == nil {
		n := int(min(blockFrames, frames-done))
		if _, err := io.ReadFull(pcm, raw[:n*8]); err != nil {
			return nil, 0, fmt.Errorf("reading song audio: %w", err)
		}
		if ctx.Err() != nil {
			break
		}
		for i := range floats[:n*2] {
			sample := math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:])) * volume
			if math.IsNaN(float64(sample)) {
				sample = 0
			}
			floats[i] = max(-1, min(1, sample))
		}
		if mp3 != nil {
			for i, value := range floats[:n*2] {
				ints[i] = int16(value * 32767)
			}
			clear(ints[n*2:])
			data, length := mp3.EncodeBufferInterleaved(ints[:])
			out.Write(data[:length])
		} else if _, err := ogg.Write(floats[:n*2]); err != nil {
			return nil, 0, err
		}
		done += int64(n)
		if progress != nil {
			progress(done)
		}
		if runtime.GOOS == "js" && time.Since(lastYield) >= 16*time.Millisecond {
			// Let the browser paint and handle input during the CPU-bound render.
			time.Sleep(time.Millisecond)
			lastYield = time.Now()
		}
	}
	if done == 0 {
		return nil, 0, ctx.Err()
	}
	if ogg != nil {
		if err := ogg.Close(); err != nil {
			return nil, 0, err
		}
	}
	if done < frames {
		return out.Bytes(), done, ctx.Err()
	}
	return out.Bytes(), done, nil
}
