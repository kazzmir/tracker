package mod

// PlaybackCheckpoint captures playback state without retaining audio queues or
// callbacks. The returned function restores it into a fresh player for this song.
func (p *Player) PlaybackCheckpoint() (int, func(*Player)) {
	state := *p
	state.Channels = nil
	state.OnChangeRow, state.OnChangeOrder, state.OnChangeSpeed = nil, nil, nil
	channels := make([]Channel, len(p.Channels))
	for i, channel := range p.Channels {
		channels[i] = *channel
		channels[i].Player, channels[i].AudioBuffer, channels[i].ScopeBuffer, channels[i].buffer = nil, nil, nil, nil
	}
	return p.CurrentRow, func(dst *Player) {
		stateWithChannels := state
		stateWithChannels.Channels = dst.Channels
		*dst = stateWithChannels
		for i, channel := range dst.Channels {
			saved := channels[i]
			saved.Player, saved.AudioBuffer, saved.ScopeBuffer, saved.buffer = dst, channel.AudioBuffer, channel.ScopeBuffer, channel.buffer
			saved.Mute = channel.Mute
			*channel = saved
		}
	}
}
