package common

import (
    "encoding/binary"
    "math"
    "sync"
)

type AudioBuffer struct {
    // mono channel buffer of samples
    Buffer []float32
    lock sync.Mutex

    start int
    end int
    count int
}

func (buffer *AudioBuffer) Lock() {
    buffer.lock.Lock()
}

func (buffer *AudioBuffer) Unlock() {
    buffer.lock.Unlock()
}

func (buffer *AudioBuffer) Clear() {
    buffer.lock.Lock()
    defer buffer.lock.Unlock()

    buffer.start = 0
    buffer.end = 0
    buffer.count = 0
}

func (buffer *AudioBuffer) Read(data []float32) int {
    buffer.lock.Lock()
    defer buffer.lock.Unlock()

    first, second := buffer.consume(len(data))
    return copy(data, first) + copy(data[len(first):], second)
}

// consume returns the contiguous spans of the ring that make up a read.
// The caller must hold the lock until it has finished using both spans.
func (buffer *AudioBuffer) consume(limit int) ([]float32, []float32) {
    count := min(limit, buffer.count)
    if count == 0 {
        return nil, nil
    }
    start := buffer.start
    first := min(count, len(buffer.Buffer)-start)
    buffer.start = (start + count) % len(buffer.Buffer)
    buffer.count -= count
    return buffer.Buffer[start:start+first], buffer.Buffer[:count-first]
}

// ReadStereoPCM writes interleaved stereo samples as little-endian float32
// frames, returning bytes written. Muting consumes samples but writes silence.
func (buffer *AudioBuffer) ReadStereoPCM(dst []byte, muted bool) int {
    buffer.lock.Lock()
    defer buffer.lock.Unlock()

    frames := min(len(dst)/8, buffer.count/2)
    first, second := buffer.consume(2*frames)
    size := 8 * frames
    if muted {
        clear(dst[:size])
        return size
    }
    offset := 0
    for _, span := range [2][]float32{first, second} {
        for _, sample := range span {
            binary.LittleEndian.PutUint32(dst[offset:], math.Float32bits(sample))
            offset += 4
        }
    }
    return size
}

// ReadPannedPCM writes mono samples as little-endian stereo float32 frames,
// applying a gain to each side. It returns the number of bytes written.
func (buffer *AudioBuffer) ReadPannedPCM(dst []byte, left, right float32) int {
    buffer.lock.Lock()
    defer buffer.lock.Unlock()

    first, second := buffer.consume(len(dst)/8)
    offset := 0
    for _, span := range [2][]float32{first, second} {
        for _, sample := range span {
            binary.LittleEndian.PutUint32(dst[offset:], math.Float32bits(sample*left))
            binary.LittleEndian.PutUint32(dst[offset+4:], math.Float32bits(sample*right))
            offset += 8
        }
    }
    return offset
}

// copy data from the start of the buffer without removing it. returns the number of samples copied
func (buffer *AudioBuffer) Peek(data []float32) int {
    buffer.lock.Lock()
    defer buffer.lock.Unlock()

    if buffer.count == 0 {
        return 0
    }

    // using copy() is much faster than a for loop, so we copy ranges of bytes out of the
    // ring buffer

    dataIndex := 0
    bufferStart := buffer.start
    bufferEnd := buffer.start + buffer.count

    if bufferEnd > len(buffer.Buffer) {
        bufferEnd = len(buffer.Buffer)
    }

    if bufferEnd - bufferStart > len(data) {
        bufferEnd = bufferStart + len(data)
    }

    copy(data[dataIndex:], buffer.Buffer[bufferStart:bufferEnd])

    copied := bufferEnd - bufferStart

    dataIndex += bufferEnd - bufferStart
    toCopy := buffer.count - (bufferEnd - bufferStart)

    if toCopy > 0 {
        // must wrap around
        bufferStart = 0
        bufferEnd = toCopy

        if bufferEnd > len(data) - dataIndex {
            bufferEnd = len(data) - dataIndex
        }

        copy(data[dataIndex:], buffer.Buffer[bufferStart:bufferStart + bufferEnd])

        copied += bufferEnd
    }

    return copied
}

// PeekLatest copies the newest samples in chronological order, without consuming them.
func (buffer *AudioBuffer) PeekLatest(data []float32) int {
    buffer.lock.Lock()
    defer buffer.lock.Unlock()

    count := min(len(data), buffer.count)
    if count == 0 {
        return 0
    }
    start := (buffer.end + len(buffer.Buffer) - count) % len(buffer.Buffer)
    first := copy(data[:count], buffer.Buffer[start:])
    copy(data[first:count], buffer.Buffer[:count-first])
    return count
}

func (buffer *AudioBuffer) UnsafeWrite(value float32) {
    if buffer.count < len(buffer.Buffer) {
        buffer.count += 1
        buffer.Buffer[buffer.end] = value
        buffer.end += 1
        if buffer.end >= len(buffer.Buffer) {
            buffer.end = 0
        }
        // buffer.end = (buffer.end + 1) % len(buffer.Buffer)
    } else {
        // log.Printf("overflow in audio buffer, dropping sample %v count is %v", value, buffer.count)

        buffer.Buffer[buffer.end] = value
        buffer.end += 1
        if buffer.end >= len(buffer.Buffer) {
            buffer.end = 0
        }
        buffer.start += 1
        if buffer.start >= len(buffer.Buffer) {
            buffer.start = 0
        }
    }
}

func (buffer *AudioBuffer) Write(data []float32, rate float32) {
    buffer.lock.Lock()
    defer buffer.lock.Unlock()

    var index float32
    for int(index) < len(data) {
        value := data[int(index)]
        index += rate
        if buffer.count >= len(buffer.Buffer) {
            break
        }

        buffer.count += 1
        buffer.Buffer[buffer.end] = value
        buffer.end = (buffer.end + 1) % len(buffer.Buffer)
    }
}

func MakeAudioBuffer(bufferSize int) *AudioBuffer {
    // log.Printf("Creating audio buffer with sample rate %d", bufferSize)
    return &AudioBuffer{
        Buffer: make([]float32, bufferSize),
    }
}

