package mod

import (
	"io"
	"reflect"
	"testing"
)

func TestProTrackerLoopAndPatternDelay(t *testing.T) {
	file := &ModFile{Channels: 2, SongLength: 1, Orders: []byte{0}, amigaTempo: true, Patterns: []Pattern{{Rows: []Row{
		{Notes: []Note{{EffectNumber: EffectExtra, EffectParameter: 0x60}, {EffectNumber: EffectSetSpeed, EffectParameter: 150}}},
		{Notes: []Note{{EffectNumber: EffectExtra, EffectParameter: 0x62}, {EffectNumber: EffectExtra, EffectParameter: 0xe1}}},
		{},
	}}}}
	player := MakePlayer(file, 48000)
	var rows []int
	player.SetOnChangeRow(func(row int) { rows = append(rows, row) })
	count, err := io.Copy(io.Discard, player.RenderToPCM())
	if err != nil {
		t.Fatal(err)
	}
	// Seven rows, three extra row durations, and the first tick still at 125 BPM.
	if want := int64((10*6*800 + 160) * 8); count != want {
		t.Fatalf("rendered %d bytes, want %d", count, want)
	}
	if want := []int{0, 1, 0, 1, 0, 1, 2}; !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows %v, want %v", rows, want)
	}
}

func TestLoopingPCMLeavesPlaybackUntouched(t *testing.T) {
	file := &ModFile{Channels: 2, SongLength: 1, Orders: []byte{0}, Patterns: []Pattern{{Rows: []Row{{}, {}}}}}
	live := MakePlayer(file, 48000)
	live.Update(0.15)
	row, tick, framesLeft := live.CurrentRow, live.tick, live.framesLeft
	live.SetOnChangeRow(func(int) { t.Fatal("offline render called a live playback callback") })

	// The two rows last 0.24 seconds, so this must advance past one pass.
	want := int64(48000 * 8)
	if n, err := io.CopyN(io.Discard, live.NewLoopingPCM(48000), want); err != nil || n != want {
		t.Fatalf("looping render read %d bytes, want %d: %v", n, want, err)
	}
	if live.CurrentRow != row || live.tick != tick || live.framesLeft != framesLeft {
		t.Fatal("offline render advanced live playback")
	}
}

func TestTickTimingAndPatternBreak(t *testing.T) {
	file := &ModFile{Channels: 2, SongLength: 2, Orders: []byte{0, 1}, Patterns: []Pattern{
		{Rows: []Row{{Notes: []Note{{EffectNumber: EffectPatternBreak, EffectParameter: 1}, {EffectNumber: EffectSetSpeed, EffectParameter: 127}}}}},
		{Rows: []Row{{}, {Notes: []Note{{EffectNumber: EffectSetSpeed, EffectParameter: 3}}}}},
	}}
	player := MakePlayer(file, 48000)
	var rows [][2]int
	player.SetOnChangeRow(func(row int) { rows = append(rows, [2]int{player.CurrentOrder, row}) })
	pcm := player.RenderToPCM()
	// The reader must also work with unaligned byte requests.
	buf := make([]byte, 137)
	n, err := io.CopyBuffer(io.Discard, struct{ io.Reader }{pcm}, buf)
	if err != nil {
		t.Fatal(err)
	}
	if n != (6+3)*944*8 {
		t.Fatalf("rendered %d bytes", n)
	}
	if want := [][2]int{{0, 0}, {1, 1}}; !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows %v, want %v", rows, want)
	}
}
