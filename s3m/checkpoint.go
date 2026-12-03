package s3m

func (v *oplVoice) clone() *oplVoice {
	if v == nil {
		return nil
	}
	copy := *v
	copy.chip = v.chip.Clone()
	return &copy
}

// PlaybackCheckpoint captures playback state without retaining audio queues or
// callbacks. The returned function restores it into a fresh player for this song.
func (p *Player) PlaybackCheckpoint() (int, func(*Player)) {
	state := *p
	state.channels = nil
	state.OnChangeRow, state.OnChangeOrder, state.OnChangeSpeed = nil, nil, nil
	channels := make([]channelState, len(p.channels))
	for i := range p.channels {
		channels[i] = p.channels[i].channelState
		channels[i].fm = channels[i].fm.clone()
	}
	return p.CurrentRow, func(dst *Player) {
		stateWithChannels := state
		stateWithChannels.channels = dst.channels
		*dst = stateWithChannels
		for i := range dst.channels {
			dst.channels[i].channelState = channels[i]
			dst.channels[i].fm = channels[i].fm.clone()
		}
	}
}
