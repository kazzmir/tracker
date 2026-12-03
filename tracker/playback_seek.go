package main

import (
	"sort"
	"time"

	"github.com/kazzmir/tracker/it"
	"github.com/kazzmir/tracker/mod"
	"github.com/kazzmir/tracker/s3m"
	"github.com/kazzmir/tracker/xm"
)

const playbackTicksPerSecond = 60
const checkpointInterval = 15 * playbackTicksPerSecond

// The UI keeps this reference when a rewind replaces the underlying player.
type playbackView struct{ TrackerPlayer }

func (view *playbackView) GetSpectrumChannel(channel int, dst []float32) int {
	if source, ok := view.TrackerPlayer.(spectrumSource); ok {
		return source.GetSpectrumChannel(channel, dst)
	}
	return 0
}

type navigationAction int

const (
	resetRow navigationAction = iota
	previousOrder
	nextOrder
)

type navigationEvent struct {
	tick   int64
	action navigationAction
}

type playbackCheckpoint struct {
	tick       int64
	navigation int
	row        int
	restore    func(TrackerPlayer)
}

type playbackTimeline struct {
	tick        int64
	target      int64
	seeking     bool
	navigation  []navigationEvent
	replayIndex int
	checkpoints []playbackCheckpoint
}

func (timeline *playbackTimeline) advance(player TrackerPlayer) {
	player.Update(1.0 / playbackTicksPerSecond)
	timeline.tick++
}

func wrapCheckpoint[Player TrackerPlayer](row int, restore func(Player)) playbackCheckpoint {
	return playbackCheckpoint{row: row, restore: func(target TrackerPlayer) { restore(target.(Player)) }}
}

func (engine *Engine) advancePlayback() {
	timeline := &engine.timeline
	timeline.advance(engine.Player)
	if timeline.tick%checkpointInterval != 0 {
		return
	}
	var checkpoint playbackCheckpoint
	switch player := engine.Player.(type) {
	case *mod.Player:
		checkpoint = wrapCheckpoint(player.PlaybackCheckpoint())
	case *s3m.Player:
		checkpoint = wrapCheckpoint(player.PlaybackCheckpoint())
	case *xm.Player:
		checkpoint = wrapCheckpoint(player.PlaybackCheckpoint())
	case *it.Player:
		checkpoint = wrapCheckpoint(player.PlaybackCheckpoint())
	default:
		return
	}
	checkpoint.tick = timeline.tick
	checkpoint.navigation = len(timeline.navigation)
	if timeline.seeking {
		checkpoint.navigation = timeline.replayIndex
	}
	timeline.checkpoints = append(timeline.checkpoints, checkpoint)
}

// Checkpoints represent the state before navigation at their exact tick.
// Discard newer snapshots so a change to playback history cannot reuse them.
func (timeline *playbackTimeline) rewind(target int64) playbackCheckpoint {
	keep := sort.Search(len(timeline.checkpoints), func(index int) bool {
		return timeline.checkpoints[index].tick > target
	})
	clear(timeline.checkpoints[keep:])
	timeline.checkpoints = timeline.checkpoints[:keep]
	if keep == 0 {
		return playbackCheckpoint{}
	}
	return timeline.checkpoints[keep-1]
}

func (action navigationAction) apply(player TrackerPlayer) {
	switch action {
	case resetRow:
		player.ResetRow()
	case previousOrder:
		player.PreviousOrder()
	case nextOrder:
		player.NextOrder()
	}
}

func (engine *Engine) navigate(action navigationAction) {
	if !engine.timeline.seeking && engine.Player.GetSongLength() > 0 {
		action.apply(engine.Player)
		engine.timeline.navigation = append(engine.timeline.navigation, navigationEvent{engine.timeline.tick, action})
	}
}

func (timeline *playbackTimeline) replayNavigation(player TrackerPlayer) {
	for timeline.replayIndex < len(timeline.navigation) {
		event := timeline.navigation[timeline.replayIndex]
		if event.tick > timeline.tick || event.tick >= timeline.target {
			break
		}
		event.action.apply(player)
		timeline.replayIndex++
	}
}

func restartPlayback(player TrackerPlayer, rate int) TrackerPlayer {
	switch player := player.(type) {
	case *mod.Player:
		return player.NewPlayback(rate)
	case *s3m.Player:
		return player.NewPlayback(rate)
	case *xm.Player:
		return player.NewPlayback(rate)
	case *it.Player:
		return player.NewPlayback(rate)
	default:
		return nil
	}
}

func (system *System) PlaybackTime() (seconds int64, seeking bool) {
	timeline := &system.engine.timeline
	return timeline.tick / playbackTicksPerSecond, timeline.seeking
}

func (system *System) SkipTime(seconds int) {
	engine := system.engine
	timeline := &engine.timeline
	if timeline.seeking || engine.preview != nil || engine.Player.GetSongLength() == 0 {
		return
	}
	target := max(0, timeline.tick+int64(seconds)*playbackTicksPerSecond)
	if target == timeline.tick {
		return
	}
	var restarted TrackerPlayer
	if target < timeline.tick {
		restarted = restartPlayback(engine.Player, engine.AudioContext.SampleRate())
		if restarted == nil {
			return
		}
	}

	// Drop both device-side audio and the player's queued output before resuming.
	engine.closePlaybackAudio()
	timeline.target, timeline.seeking = target, true
	timeline.replayIndex = len(timeline.navigation)
	if restarted != nil {
		checkpoint := timeline.rewind(target)
		if checkpoint.restore != nil {
			checkpoint.restore(restarted)
		}
		timeline.tick, timeline.replayIndex = checkpoint.tick, checkpoint.navigation
		engine.Player = restarted
		engine.playbackView.TrackerPlayer = restarted
		engine.bindPlaybackHooks()
		engine.UIHooks.UpdateOrder(restarted.GetCurrentOrder(), restarted.GetPattern())
		engine.UIHooks.UpdateRow(checkpoint.row)
		engine.UIHooks.UpdateSpeed(restarted.GetSpeed(), restarted.GetBPM())
	}
}

func (engine *Engine) advanceSeek() {
	timeline := &engine.timeline
	// Replay small batches on the game thread so even a long rewind leaves the UI responsive.
	deadline := time.Now().Add(8 * time.Millisecond)
	for timeline.tick < timeline.target && time.Now().Before(deadline) {
		timeline.replayNavigation(engine.Player)
		engine.advancePlayback()
	}
	if timeline.tick == timeline.target {
		timeline.navigation = timeline.navigation[:timeline.replayIndex]
		if player, ok := engine.Player.(interface{ DiscardAudio() }); ok {
			player.DiscardAudio()
		}
		engine.openPlaybackAudio()
		timeline.seeking = false
	}
}
