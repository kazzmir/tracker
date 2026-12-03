package main

import (
	"testing"

	"github.com/kazzmir/tracker/common"
)

type timelineTestPlayer struct {
	common.DummyPlayer
	updates int
	orders  int
}

func (player *timelineTestPlayer) Update(delta float32) {
	if delta == 1.0/playbackTicksPerSecond {
		player.updates++
	}
}

func (player *timelineTestPlayer) NextOrder() { player.orders++ }

func (*timelineTestPlayer) GetSongLength() int { return 10 }

func TestForwardTimeSkip(test *testing.T) {
	for _, seconds := range []int{5, 10, 30, 60} {
		player := &timelineTestPlayer{}
		engine := &Engine{Player: player, Paused: true}
		system := &System{engine: engine}
		system.SkipTime(seconds)
		for engine.timeline.seeking {
			engine.advanceSeek()
		}
		position, seeking := system.PlaybackTime()
		if position != int64(seconds) || seeking || player.updates != seconds*playbackTicksPerSecond || !engine.Paused {
			test.Fatalf("skip %d: position=%d, seeking=%v, updates=%d, paused=%v", seconds, position, seeking, player.updates, engine.Paused)
		}
	}
}

func TestRewindReplaysNavigationBeforeTarget(test *testing.T) {
	player := &timelineTestPlayer{}
	engine := &Engine{Player: player, timeline: playbackTimeline{
		seeking: true,
		target:  5 * playbackTicksPerSecond,
		navigation: []navigationEvent{
			{2 * playbackTicksPerSecond, nextOrder},
			{7 * playbackTicksPerSecond, nextOrder},
		},
	}}
	for engine.timeline.seeking {
		engine.advanceSeek()
	}
	if player.updates != 5*playbackTicksPerSecond || player.orders != 1 || len(engine.timeline.navigation) != 1 {
		test.Fatalf("rewind: updates=%d, order=%d, events=%v", player.updates, player.orders, engine.timeline.navigation)
	}
}
