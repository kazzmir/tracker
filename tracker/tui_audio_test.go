//go:build !js

package main

import (
	"bytes"
	"io"
	"testing"

	"github.com/kazzmir/tracker/s3m"
)

func TestTUIPCMPlaysContinuouslyWithoutUITicks(t *testing.T) {
	const rate = 44100
	wave := []float32{.25, .5, .25, -.25, -.5, -.25}
	rows := make([][]s3m.Note, 64)
	rows[0] = []s3m.Note{
		{ChangeNote: true, ChangeSample: true, Note: 0x40, SampleNumber: 1},
		{ChangeNote: true, ChangeSample: true, Note: 0x44, SampleNumber: 1},
	}
	file := &s3m.S3MFile{
		Orders: []byte{0}, Patterns: []s3m.Pattern{{Rows: rows}},
		ChannelMap: map[int]int{0: 0, 1: 1}, ChannelPanning: map[int]int{0: 0, 1: 256},
		GlobalVolume: 64, MixVolume: 128,
		Instruments: []s3m.Instrument{{MiddleC: 8363, Volume: 64, Loop: true, LoopEnd: len(wave), Data: wave}},
	}
	player := s3m.MakePlayer(file, rate)
	model := newTrackerTUI(player, rate)
	pcm := model.newPCM()
	want := make([]byte, rate*stereoFrameBytes/2)
	if _, err := io.ReadFull(player.NewLoopingPCM(rate), want); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(want, make([]byte, len(want))) {
		t.Fatal("test module rendered silence")
	}

	got := make([]byte, len(want))
	// Vary read sizes, including requests that split frames, to catch gaps or
	// duplicated samples at buffer boundaries. No Bubble Tea ticks are sent.
	readSizes := []int{3, 1024, 8192, 15, 16000}
	done := make(chan error, 1)
	go func() {
		for offset, reads := 0, 0; offset < len(got); reads++ {
			end := min(offset+readSizes[reads%len(readSizes)], len(got))
			if _, err := io.ReadFull(pcm, got[offset:end]); err != nil {
				done <- err
				return
			}
			offset = end
		}
		done <- nil
	}()
	// Snapshot the pattern and the spectrum while the audio stream runs.
	spectrum := newSpectrum(rate)
	for range 20 {
		model.View()
		spectrum.update(pcm, 1, 1.0/60)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("live audio differs from offline audio at byte %d", i)
		}
	}
	if model.row <= 0 {
		t.Fatal("pulling audio did not advance the visible row")
	}
}
