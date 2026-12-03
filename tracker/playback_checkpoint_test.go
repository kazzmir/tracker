package main

import (
	"testing"

	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/kazzmir/tracker/mod"
)

func TestCheckpointRewind(test *testing.T) {
	file := &mod.ModFile{Channels: 1, SongLength: 2, Orders: []byte{0, 1}, Patterns: []mod.Pattern{
		{Rows: make([]mod.Row, 64)}, {Rows: make([]mod.Row, 64)},
	}}
	const rate = 8000
	player := mod.MakePlayer(file, rate)
	engine := &Engine{Player: player, playbackView: &playbackView{TrackerPlayer: player}, AudioContext: audio.NewContext(rate)}
	engine.UIHooks = UIHooks{UpdateRow: func(int) {}, UpdateOrder: func(int, int) {}, UpdateSpeed: func(int, int) {}}
	system := &System{engine: engine}
	const target = 32 * playbackTicksPerSecond
	var wantOrder, wantRow int
	for tick := range 37 * playbackTicksPerSecond {
		if tick == 29*playbackTicksPerSecond || tick == 31*playbackTicksPerSecond || tick == 35*playbackTicksPerSecond {
			engine.navigate(nextOrder)
		}
		if tick == target {
			wantOrder, wantRow = player.GetCurrentOrder(), player.CurrentRow
		}
		engine.advancePlayback()
	}
	system.SkipTime(-5)
	if got := engine.timeline.tick; got != 30*playbackTicksPerSecond {
		test.Fatalf("rewind began at tick %d, want the 30-second checkpoint", got)
	}
	for engine.timeline.seeking {
		engine.advanceSeek()
	}
	engine.closePlaybackAudio()
	resumed := engine.Player.(*mod.Player)
	if engine.timeline.tick != target || resumed.CurrentRow != wantRow || resumed.GetCurrentOrder() != wantOrder || len(engine.timeline.navigation) != 2 {
		test.Fatalf("rewind got tick=%d order=%d row=%d navigation=%v; want tick=%d order=%d row=%d and two events",
			engine.timeline.tick, resumed.GetCurrentOrder(), resumed.CurrentRow, engine.timeline.navigation, target, wantOrder, wantRow)
	}
}

func TestRewindPrunesFutureCheckpoints(test *testing.T) {
	timeline := playbackTimeline{checkpoints: []playbackCheckpoint{{tick: 900}, {tick: 1800}, {tick: 2700}}}
	if got := timeline.rewind(1800); got.tick != 1800 || len(timeline.checkpoints) != 2 {
		test.Fatalf("rewind selected %d and kept %d checkpoints", got.tick, len(timeline.checkpoints))
	}
	if got := timeline.rewind(100); got.tick != 0 || len(timeline.checkpoints) != 0 {
		test.Fatalf("rewind before the first checkpoint selected %d and kept %d checkpoints", got.tick, len(timeline.checkpoints))
	}
}
