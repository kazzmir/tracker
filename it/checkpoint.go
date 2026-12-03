package it

import "slices"

// PlaybackCheckpoint captures playback state without retaining audio queues or
// callbacks. The returned function restores it into a fresh player for this song.
func (player *Player) PlaybackCheckpoint() (int, func(*Player)) {
	state := *player
	state.channels = nil
	state.onRow, state.onOrder, state.onSpeed = nil, nil, nil
	channels := make([]channelState, len(player.channels))
	for index := range player.channels {
		saved := player.channels[index].channelState
		saved.tails = slices.Clone(saved.tails)
		channels[index] = saved
	}
	return player.row, func(target *Player) {
		stateWithChannels := state
		stateWithChannels.channels = target.channels
		*target = stateWithChannels
		for index, saved := range channels {
			saved.tails = slices.Clone(saved.tails)
			target.channels[index].channelState = saved
		}
	}
}
