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
			var progress int64
			data, rendered, err := Encode(t.Context(), bytes.NewReader(pcm), format, frames, 0.6, func(n int64) { progress = n })
			if err != nil {
				t.Fatal(err)
			}
			if progress != frames || rendered != frames {
				t.Fatalf("reported %d in progress and returned %d frames; want %d", progress, rendered, frames)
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
				if decoder.SampleRate() != SampleRate || int64(len(decoded)) != want*4 {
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
			if decoder.SampleRate() != SampleRate || decoder.Channels() != 2 || decoder.Length() != frames {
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
				if err != nil || int64(total) > frames*2 {
					t.Fatalf("read %d samples, error: %v", total, err)
				}
			}
			var peak float32
			for i := 0; i < total; i += 2 {
				peak = max(peak, decoded[i])
			}
			if int64(total) != frames*2 || peak < 0.15 {
				t.Fatalf("Ogg: got %d samples, peak %f", total, peak)
			}
		})
	}
}

func TestMaxDuration(t *testing.T) {
	frames, err := FramesForMinutes(1000)
	if want := int64(1000 * 60 * SampleRate); err != nil || frames != want {
		t.Fatalf("1000 minutes: got %d frames and %v, want %d frames", frames, err, want)
	}
	// Verify Encode accepts the limit without rendering the whole track.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if data, rendered, err := Encode(ctx, nil, MP3, frames, 1, nil); !errors.Is(err, context.Canceled) || rendered != 0 || len(data) != 0 {
		t.Fatalf("canceled render returned %d bytes, %d frames and %v", len(data), rendered, err)
	}
}

func TestInvalidDuration(t *testing.T) {
	for _, minutes := range []float64{0, -1, 1000.01, math.NaN(), math.Inf(1)} {
		if _, err := FramesForMinutes(minutes); err == nil {
			t.Errorf("accepted invalid duration %v", minutes)
		}
	}
}

func TestEncodeCancellation(t *testing.T) {
	for _, format := range []Format{MP3, Ogg} {
		t.Run(string(format), func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			pcm := bytes.NewReader(make([]byte, 2*blockFrames*8))
			data, rendered, err := Encode(ctx, pcm, format, MaxMinutes*60*SampleRate, 1, func(int64) { cancel() })
			if !errors.Is(err, context.Canceled) || rendered != blockFrames || pcm.Len() != blockFrames*8 {
				t.Fatalf("canceled render returned %d frames, left %d unread PCM bytes and returned %v", rendered, pcm.Len(), err)
			}
			if format == MP3 {
				decoder, err := mp3.NewDecoder(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				n, err := io.Copy(io.Discard, decoder)
				if err != nil || n != blockFrames*4 {
					t.Fatalf("decoded %d MP3 bytes, error: %v", n, err)
				}
				return
			}
			decoder, err := oggvorbis.NewReader(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			var decoded [blockFrames * 2]float32
			var total int
			for {
				n, err := decoder.Read(decoded[:])
				total += n
				if err == io.EOF {
					break
				}
				if err != nil || n == 0 || total > blockFrames*2 {
					t.Fatalf("read %d Ogg samples, error: %v", total, err)
				}
			}
			if total != blockFrames*2 || decoder.Length() != blockFrames {
				t.Fatalf("decoded %d Ogg samples (length %d frames)", total, decoder.Length())
			}
		})
	}
}
