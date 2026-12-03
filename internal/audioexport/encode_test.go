package audioexport

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"testing"

	"github.com/hajimehoshi/go-mp3"
	"github.com/jfreymuth/oggvorbis"
)

func TestEncode(t *testing.T) {
	frames, err := FramesForMinutes(0.0123) // Not an exact multiple of an MP3 frame.
	if err != nil {
		t.Fatal(err)
	}
	pcm := make([]byte, frames*8)
	for i := range frames {
		value := float32(0.5 * math.Sin(2*math.Pi*440*float64(i)/SampleRate))
		binary.LittleEndian.PutUint32(pcm[i*8:], math.Float32bits(value))
	}
	for _, format := range []Format{MP3, Ogg} {
		t.Run(string(format), func(t *testing.T) {
			var progress int
			data, err := Encode(t.Context(), bytes.NewReader(pcm), format, frames, 0.6, func(n int) { progress = n })
			if err != nil {
				t.Fatal(err)
			}
			if progress != frames {
				t.Fatalf("progress = %d, want %d", progress, frames)
			}
			if format == MP3 {
				decoder, err := mp3.NewDecoder(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				decoded, err := io.ReadAll(decoder)
				if err != nil {
					t.Fatal(err)
				}
				want := (frames + blockFrames - 1) / blockFrames * blockFrames
				if decoder.SampleRate() != SampleRate || len(decoded) != want*4 {
					t.Fatalf("decoded %d stereo frames at %d Hz, want %d at %d Hz", len(decoded)/4, decoder.SampleRate(), want, SampleRate)
				}
				var peak int16
				for i := 0; i < len(decoded); i += 4 {
					peak = max(peak, int16(binary.LittleEndian.Uint16(decoded[i:])))
				}
				if peak < 5000 {
					t.Fatalf("MP3 is unexpectedly quiet: peak %d", peak)
				}
				return
			}
			decoder, err := oggvorbis.NewReader(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if decoder.SampleRate() != SampleRate || decoder.Channels() != 2 || decoder.Length() != int64(frames) {
				t.Fatalf("Ogg: %d Hz, %d channels, %d frames", decoder.SampleRate(), decoder.Channels(), decoder.Length())
			}
			decoded := make([]float32, frames*2+2)
			var total int
			for {
				n, err := decoder.Read(decoded[total:])
				total += n
				if err == io.EOF {
					break
				}
				if err != nil || total > frames*2 {
					t.Fatalf("read %d samples, error: %v", total, err)
				}
			}
			var peak float32
			for i := 0; i < total; i += 2 {
				peak = max(peak, decoded[i])
			}
			if total != frames*2 || peak < 0.15 {
				t.Fatalf("Ogg: got %d samples, peak %f", total, peak)
			}
		})
	}
}

func TestMaxDuration(t *testing.T) {
	frames, err := FramesForMinutes(90)
	if want := 90 * 60 * SampleRate; err != nil || frames != want {
		t.Fatalf("90 minutes: got %d frames and %v, want %d frames", frames, err, want)
	}
	// Verify Encode accepts the limit without rendering the whole track.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Encode(ctx, nil, MP3, frames, 1, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("encoder rejected maximum duration: %v", err)
	}
}

func TestInvalidDuration(t *testing.T) {
	for _, minutes := range []float64{0, -1, 90.01, math.NaN(), math.Inf(1)} {
		if _, err := FramesForMinutes(minutes); err == nil {
			t.Errorf("accepted invalid duration %v", minutes)
		}
	}
}

func TestEncodeCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	frames := 2 * blockFrames
	data, err := Encode(ctx, bytes.NewReader(make([]byte, frames*8)), MP3, frames, 1, func(int) { cancel() })
	if !errors.Is(err, context.Canceled) || len(data) != 0 {
		t.Fatalf("canceled render returned %d bytes and %v", len(data), err)
	}
}
