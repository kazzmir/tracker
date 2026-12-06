package main

import (
	"bytes"
	"io"
	"testing"
)

func TestPlaybackPCMPadsUnderruns(t *testing.T) {
	for _, samples := range [][]byte{nil, {1, 2, 3, 4, 5, 6, 7, 8}} {
		// A live reader can temporarily return no data without reaching EOF.
		reader := playbackPCM{readFunc(func(dst []byte) (int, error) {
			return copy(dst, samples), nil
		})}
		dst := bytes.Repeat([]byte{0xFF}, 16)
		n, err := reader.Read(dst)
		want := make([]byte, len(dst))
		copy(want, samples)
		if n != len(dst) || err != nil || !bytes.Equal(dst, want) {
			t.Fatalf("Read = %d, %v, %v; want %d, nil, %v", n, err, dst, len(dst), want)
		}
	}
}

func TestPlaybackPCMPreservesEOF(t *testing.T) {
	reader := playbackPCM{bytes.NewReader(nil)}
	if n, err := reader.Read(make([]byte, 8)); n != 0 || err != io.EOF {
		t.Fatalf("Read = %d, %v; want 0, EOF", n, err)
	}
}

type readFunc func([]byte) (int, error)

func (read readFunc) Read(dst []byte) (int, error) { return read(dst) }
