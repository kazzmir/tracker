package mod

// PlaybackCheckpoint captures playback state without retaining audio queues or
// callbacks. The returned function restores it into a fresh player for this song.
func (player *Player) PlaybackCheckpoint() (int, func(*Player)) {
	state := *player
	state.Channels = nil
	state.OnChangeRow, state.OnChangeOrder, state.OnChangeSpeed = nil, nil, nil
	channels := make([]Channel, len(player.Channels))
	for index, channel := range player.Channels {
		saved := *channel
		saved.Player, saved.AudioBuffer, saved.ScopeBuffer, saved.buffer = nil, nil, nil, nil
		channels[index] = saved
	}
	return player.CurrentRow, func(target *Player) {
		stateWithChannels := state
		stateWithChannels.Channels = target.Channels
		*target = stateWithChannels
		for index, channel := range target.Channels {
			saved := channels[index]
			saved.Player, saved.AudioBuffer, saved.ScopeBuffer, saved.buffer = target, channel.AudioBuffer, channel.ScopeBuffer, channel.buffer
			saved.Mute = channel.Mute
			*channel = saved
		}
	}
}
