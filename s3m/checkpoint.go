package s3m

func (voice *oplVoice) clone() *oplVoice {
	if voice == nil {
		return nil
	}
	cloned := *voice
	cloned.chip = voice.chip.Clone()
	return &cloned
}

// PlaybackCheckpoint captures playback state without retaining audio queues or
// callbacks. The returned function restores it into a fresh player for this song.
func (player *Player) PlaybackCheckpoint() (int, func(*Player)) {
	state := *player
	state.channels = nil
	state.OnChangeRow, state.OnChangeOrder, state.OnChangeSpeed = nil, nil, nil
	channels := make([]channelState, len(player.channels))
	for index := range player.channels {
		saved := player.channels[index].channelState
		saved.fm = saved.fm.clone()
		channels[index] = saved
	}
	return player.CurrentRow, func(target *Player) {
		stateWithChannels := state
		stateWithChannels.channels = target.channels
		*target = stateWithChannels
		for index, saved := range channels {
			saved.fm = saved.fm.clone()
			target.channels[index].channelState = saved
		}
	}
}
