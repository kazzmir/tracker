package it

import "slices"

// PlaybackCheckpoint captures playback state without retaining audio queues or
// callbacks. The returned function restores it into a fresh player for this song.
func (p *Player) PlaybackCheckpoint() (int, func(*Player)) {
	state := *p
	state.channels = nil
	state.onRow, state.onOrder, state.onSpeed = nil, nil, nil
	channels := make([]channelState, len(p.channels))
	for i := range p.channels {
		channels[i] = p.channels[i].channelState
		channels[i].tails = slices.Clone(channels[i].tails)
	}
	return p.row, func(dst *Player) {
		stateWithChannels := state
		stateWithChannels.channels = dst.channels
		*dst = stateWithChannels
		for i := range dst.channels {
			dst.channels[i].channelState = channels[i]
			dst.channels[i].tails = slices.Clone(channels[i].tails)
		}
	}
}
