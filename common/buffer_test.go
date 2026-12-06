package common

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"
)

func TestPeekLatestAcrossWrap(t *testing.T) {
	buffer := MakeAudioBuffer(5)
	for _, sample := range []float32{1, 2, 3, 4, 5, 6, 7} {
		buffer.UnsafeWrite(sample)
	}
	latest := make([]float32, 3)
	if count := buffer.PeekLatest(latest); count != 3 || !slices.Equal(latest, []float32{5, 6, 7}) {
		t.Fatalf("latest %v (%d samples)", latest, count)
	}
	all := make([]float32, 6)
	if count := buffer.Read(all); count != 5 || !slices.Equal(all[:count], []float32{3, 4, 5, 6, 7}) {
		t.Fatalf("read after peek %v (%d samples)", all, count)
	}
}

func pcmSamples(data []byte) []float32 {
	samples := make([]float32, len(data)/4)
	for index := range samples {
		samples[index] = math.Float32frombits(binary.LittleEndian.Uint32(data[index*4:]))
	}
	return samples
}

func TestReadStereoPCMAcrossWrap(t *testing.T) {
	buffer := MakeAudioBuffer(6)
	for _, sample := range []float32{0, 0, 1, -1, 2, -2, 3, -3, 4, -4} {
		buffer.UnsafeWrite(sample)
	}
	var dst [17]byte
	dst[16] = 0xff
	count := buffer.ReadStereoPCM(dst[:], false)
	if samples := pcmSamples(dst[:count]); !slices.Equal(samples, []float32{2, -2, 3, -3}) || dst[16] != 0xff {
		t.Fatalf("stereo PCM = %v, trailing byte = %x", samples, dst[16])
	}
	if count := buffer.ReadStereoPCM(dst[:], true); count != 8 || !slices.Equal(pcmSamples(dst[:count]), []float32{0, 0}) {
		t.Fatalf("muted PCM = %v (%d bytes)", pcmSamples(dst[:count]), count)
	}
	if count := buffer.ReadStereoPCM(dst[:], false); count != 0 {
		t.Fatalf("muted read did not drain the buffer: %d bytes left", count)
	}
}

func TestReadPannedPCM(t *testing.T) {
	buffer := MakeAudioBuffer(2)
	buffer.UnsafeWrite(0.5)
	buffer.UnsafeWrite(-1)
	var dst [24]byte
	count := buffer.ReadPannedPCM(dst[:], 0.5, 0.25)
	if samples := pcmSamples(dst[:count]); !slices.Equal(samples, []float32{0.25, 0.125, -0.5, -0.25}) {
		t.Fatalf("panned PCM = %v (%d bytes)", samples, count)
	}
}
