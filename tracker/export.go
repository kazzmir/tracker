package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/audio/mp3"
	"github.com/hajimehoshi/ebiten/v2/audio/vorbis"
	"github.com/kazzmir/tracker/internal/audioexport"
)

type exportResult struct {
	data     []byte
	name     string
	format   audioexport.Format
	duration time.Duration
	err      error
}

type exportJob struct {
	cancel   context.CancelFunc
	result   chan exportResult
	progress atomic.Int32
}

func (system *System) startExport(minutes float64, format audioexport.Format) (*exportJob, error) {
	frames, err := audioexport.FramesForMinutes(minutes)
	if err != nil {
		return nil, err
	}
	engine := system.engine
	source, ok := engine.Player.(interface{ NewLoopingPCM(int) io.Reader })
	if !ok || engine.Player.GetSongLength() == 0 {
		return nil, fmt.Errorf("load a song first")
	}
	// Take a snapshot on the UI thread; the worker advances only the new player.
	pcm := source.NewLoopingPCM(audioexport.SampleRate)
	volume := float32(engine.volume)
	name := audioExportName(engine.Player.GetName(), format)
	ctx, cancel := context.WithCancel(engine.quit)
	job := &exportJob{cancel: cancel, result: make(chan exportResult, 1)}
	go func() {
		defer cancel()
		data, rendered, err := audioexport.Encode(ctx, pcm, format, frames, volume, func(done int) {
			job.progress.Store(int32(int64(done) * 100 / int64(frames)))
		})
		job.result <- exportResult{
			data: data, name: name, format: format, err: err,
			duration: time.Duration(rendered) * time.Second / audioexport.SampleRate,
		}
	}()
	return job, nil
}

func audioExportName(song string, format audioexport.Format) string {
	song = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == ' ' {
			return r
		}
		return '_'
	}, song)
	chars := []rune(strings.Trim(song, " _-"))
	if len(chars) == 0 {
		chars = []rune("tracker-song")
	}
	return string(chars[:min(len(chars), 40)]) + "." + string(format)
}

func (system *System) playExport(result exportResult) error {
	engine := system.engine
	var stream interface {
		io.Reader
		SampleRate() int
		Length() int64
	}
	var err error
	switch result.format {
	case audioexport.MP3:
		stream, err = mp3.DecodeF32(bytes.NewReader(result.data))
	case audioexport.Ogg:
		stream, err = vorbis.DecodeF32(bytes.NewReader(result.data))
	default:
		return fmt.Errorf("unsupported playback format")
	}
	if err != nil {
		return err
	}
	var pcm io.Reader = stream
	if rate := engine.AudioContext.SampleRate(); rate != stream.SampleRate() {
		pcm = audio.ResampleReaderF32(stream, stream.Length(), stream.SampleRate(), rate)
	}
	preview, err := engine.AudioContext.NewPlayerF32(pcm)
	if err != nil {
		return err
	}
	if engine.preview != nil {
		engine.preview.Close()
	}
	for _, channel := range engine.Players {
		channel.Pause()
	}
	engine.preview = preview
	preview.Play()
	return nil
}

func (engine *Engine) stopExportPreview() {
	if engine.preview == nil {
		return
	}
	engine.preview.Close()
	engine.preview = nil
	if !engine.Paused && engine.AudioContext.IsReady() {
		for _, channel := range engine.Players {
			channel.Play()
		}
	}
}

func (system *System) exportPosition() time.Duration {
	if preview := system.engine.preview; preview != nil {
		return preview.Position()
	}
	return 0
}

func (system *System) stopExport() { system.engine.stopExportPreview() }
