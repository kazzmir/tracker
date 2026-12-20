package xm

import (
    "io"
    "bufio"
    "fmt"
    "bytes"
    "encoding/binary"

    "github.com/kazzmir/tracker/common"
)

type XMFile struct {
    Name string
    Orders []byte
    Instruments []*Instrument
    Patterns []Pattern
    Channels int // number of channels in the song
    BPM uint16 // beats per minute
    Tempo uint16 // tempo in ticks per beat
    LinearPeriods bool
    linearPanning bool
}

func (file *XMFile) GetPattern(order int) *Pattern {
    if order < 0 || order >= len(file.Orders) {
        return nil
    }

    return &file.Patterns[file.Orders[order]]
}

type Note struct {
    NoteNumber uint8 // 0-97
    HasNote bool
    Instrument uint8
    HasInstrument bool
    Volume uint8
    HasVolume bool
    EffectType uint8 // 0-15
    HasEffectType bool
    EffectParameter uint8 // 0-255
    HasEffectParameter bool
}

func (note *Note) GetNotePosition() int {
    if !note.HasNote {
        return -1
    }
    return int(note.NoteNumber) // 0-96
}

func (note *Note) GetName() string {
    return note.GetNoteName()
}

func (note *Note) GetSampleName() string {
    if note.HasInstrument {
        return fmt.Sprintf(" %02d", note.Instrument)
    }
    return "--"
}

func (note *Note) GetNoteName() string {
    // 1 is c-1
    // 12 is b-1
    // 13 is c-2

    if !note.HasNote {
        return "---"
    }

    noteNames := []string{
        "C-", "C#","D-", "D#","E-","F-","F#","G-","G#","A-","A#","B-",
    }

    noteIndex := int(note.NoteNumber-1) % 12
    octave := (int(note.NoteNumber-1) / 12) + 1

    if noteIndex < 0 || noteIndex >= len(noteNames) {
        return "---"
    }

    return fmt.Sprintf("%s%d", noteNames[noteIndex], octave)
}

func (note *Note) GetEffectName() string {
    effects := []string{
        "0", "1", "2", "3", "4", "5", "6", "7", "8", "9",
        "A", "B", "C", "D", "E", "F", "G", "H", "I", "J",
        "K", "L", "M", "N", "O", "P", "Q", "R", "S", "T",
        "U", "V", "W", "X", "Y", "Z",
        "X", // extra fine portamento is 33
    }

    if int(note.EffectType) < len(effects) {
        return fmt.Sprintf("%s%02X", effects[note.EffectType], note.EffectParameter)
    }

    return "?"
}

func (note *Note) String() string {
    var out bytes.Buffer

    out.WriteString(note.GetNoteName())
    if note.HasInstrument {
        out.WriteString(fmt.Sprintf(" %02d", note.Instrument))
    } else {
        out.WriteString(" --")
    }

    if note.HasVolume {
        out.WriteString(fmt.Sprintf("v%02d", note.Volume))
    } else {
        out.WriteString("v--")
    }

    if note.HasEffectType {
        out.WriteString(" ")
        out.WriteString(note.GetEffectName())
        out.WriteString(fmt.Sprintf("%02X", note.EffectParameter))
    } else {
        out.WriteString(" ---")
    }

    return out.String()
}

type Pattern struct {
    Rows uint16
    PatternData []byte // packed data

    parsedNotes []Note
}

type Instrument struct {
    Name string
    Samples []Sample
    Keymap [96]byte
    VolumeEnvelope Envelope
    PanEnvelope Envelope
    Fadeout uint16
    VibratoType, VibratoSweep, VibratoDepth, VibratoRate byte
}

type Envelope struct {
    Points [24]uint16 // pairs of tick and value
    Count, Sustain, LoopStart, LoopEnd, Flags byte
}

type Sample struct {
    Name string
    Length uint32
    LoopStart uint32
    LoopLength uint32
    Volume uint8
    FineTune int8
    Type uint8
    Panning uint8
    RelativeNoteNumber int8
    CompressionType uint8

    Data []float32
}

func (pattern *Pattern) ParseNotes() []Note {
    return pattern.parseNotes(common.Diagnostics{})
}

func (pattern *Pattern) parseNotes(logger common.Diagnostics) []Note {
    var notes []Note

    reader := bytes.NewReader(pattern.PatternData)

    for {
        value, err := reader.ReadByte()
        if err != nil {
            break
        }

        noteFollows := true
        instrumentFollows := true
        volumeFollows := true
        effectFollows := true
        effectParameterFollows := true

        var note Note

        noteByte := value

        if value & 0x80 != 0 {
            noteFollows = value & 0b0001 != 0
            instrumentFollows = value & 0b0010 != 0
            volumeFollows = value & 0b0100 != 0
            effectFollows = value & 0b1000 != 0
            effectParameterFollows = value & 0b10000 != 0

            if noteFollows {
                noteByte, err = reader.ReadByte()
                if err != nil {
                    logger.Printf("Error reading note byte: %v", err)
                    break
                }
            }
        }

        if noteFollows {
            note.HasNote = true
            note.NoteNumber = noteByte
        }

        if instrumentFollows {
            instrument, err := reader.ReadByte()
            if err != nil {
                logger.Printf("Error reading instrument: %v", err)
                break
            }

            note.HasInstrument = true
            note.Instrument = instrument
        }

        if volumeFollows {
            volume, err := reader.ReadByte()
            if err != nil {
                logger.Printf("Error reading volume: %v", err)
                break
            }

            note.HasVolume = true
            note.Volume = volume
        }

        if effectFollows {
            effectType, err := reader.ReadByte()
            if err != nil {
                logger.Printf("Error reading effect type: %v", err)
                break
            }
            note.HasEffectType = true
            note.EffectType = effectType
        }

        if effectParameterFollows {
            effectParameter, err := reader.ReadByte()
            if err != nil {
                logger.Printf("Error reading effect parameter: %v", err)
                break
            }
            note.HasEffectParameter = true
            note.EffectParameter = effectParameter
        }

        notes = append(notes, note)
    }

    return notes
}

/*
func (pattern *Pattern) GetRows(channels int) [][]Note {
    notes := pattern.ParseNotes()
    var rows [][]Note
    var currentRow []Note

    for i := range notes {
        currentRow = append(currentRow, notes[i])

        if len(currentRow) == channels {
            rows = append(rows, currentRow)
            currentRow = []Note{}
        }
    }

    return rows
}
*/


func (pattern *Pattern) GetRow(row int, channels int) []Note {
    if row < 0 || row >= int(pattern.Rows) || len(pattern.PatternData) == 0 {
        return nil
    }

    if len(pattern.parsedNotes) == 0 {
        pattern.parsedNotes = pattern.ParseNotes()
    }

    rowStart := row * channels
    rowEnd := rowStart + channels

    if rowStart >= len(pattern.parsedNotes) {
        return nil
    }
    return pattern.parsedNotes[rowStart:min(rowEnd, len(pattern.parsedNotes))]
}

func Load(reader_ io.ReadSeeker, options ...common.PlayerOption) (*XMFile, error) {
    logger := common.NewDiagnostics(options...)
    reader := bufio.NewReader(reader_)

    maximumFileSize, err := reader_.Seek(0, io.SeekEnd)
    if err != nil {
        return nil, fmt.Errorf("Error seeking to end of file: %v", err)
    }

    _, err = reader_.Seek(0, io.SeekStart)
    if err != nil {
        return nil, fmt.Errorf("Error seeking to start of file: %v", err)
    }

    idText := make([]byte, 17)
    _, err = io.ReadFull(reader, idText)
    if err != nil {
        return nil, err
    }

    id := string(idText)
    logger.Printf("XM ID: '%s'", id)

    moduleName := make([]byte, 20)
    _, err = io.ReadFull(reader, moduleName)
    if err != nil {
        return nil, err
    }

    moduleName = bytes.TrimRight(moduleName, "\x00")
    logger.Printf("Module Name: '%s'", moduleName)

    check, err := reader.ReadByte()
    if err != nil {
        return nil, err
    }

    if check != 0x1a {
        return nil, fmt.Errorf("Expected 0x1a but got 0x%x", check)
    }

    trackerName := make([]byte, 20)
    _, err = io.ReadFull(reader, trackerName)
    if err != nil {
        return nil, err
    }
    trackerName = bytes.TrimRight(trackerName, "\x00")
    logger.Printf("Tracker Name: '%s'", trackerName)

    var versionNumber uint16
    err = binary.Read(reader, binary.LittleEndian, &versionNumber)

    if err != nil {
        return nil, fmt.Errorf("Error reading version number: %v", err)
    }

    logger.Printf("Version Number: %d", versionNumber)

    var headerSize uint32
    err = binary.Read(reader, binary.LittleEndian, &headerSize)
    if err != nil {
        return nil, fmt.Errorf("Error reading header size: %v", err)
    }

    logger.Printf("Header Size: %d", headerSize)

    if headerSize < 20 + 1 {
        return nil, fmt.Errorf("header size was invalid, must be at least 21 but was %d", headerSize)
    }

    var songLength uint16
    err = binary.Read(reader, binary.LittleEndian, &songLength)
    if err != nil {
        return nil, fmt.Errorf("Error reading song length: %v", err)
    }
    logger.Printf("Song Length: %d", songLength)

    if songLength < 1 || songLength > 256 {
        return nil, fmt.Errorf("Song length is invalid, must be between 1 and 256, got %d", songLength)
    }

    var restartPosition uint16
    err = binary.Read(reader, binary.LittleEndian, &restartPosition)
    if err != nil {
        return nil, fmt.Errorf("Error reading restart position: %v", err)
    }
    logger.Printf("Restart Position: %d", restartPosition)

    var channelCount uint16
    err = binary.Read(reader, binary.LittleEndian, &channelCount)
    if err != nil {
        return nil, fmt.Errorf("Error reading channel count: %v", err)
    }
    logger.Printf("Channel Count: %d", channelCount)

    var patternCount uint16
    err = binary.Read(reader, binary.LittleEndian, &patternCount)
    if err != nil {
        return nil, fmt.Errorf("Error reading pattern count: %v", err)
    }
    logger.Printf("Pattern Count: %d", patternCount)

    var instrumentCount uint16
    err = binary.Read(reader, binary.LittleEndian, &instrumentCount)
    if err != nil {
        return nil, fmt.Errorf("Error reading instrument count: %v", err)
    }
    logger.Printf("Instrument Count: %d", instrumentCount)

    var flags uint16
    err = binary.Read(reader, binary.LittleEndian, &flags)
    if err != nil {
        return nil, fmt.Errorf("Error reading flags: %v", err)
    }
    logger.Printf("Flags: %d", flags)

    var tempo uint16
    err = binary.Read(reader, binary.LittleEndian, &tempo)
    if err != nil {
        return nil, fmt.Errorf("Error reading tempo: %v", err)
    }
    logger.Printf("Tempo: %d", tempo)

    var bpm uint16
    err = binary.Read(reader, binary.LittleEndian, &bpm)
    if err != nil {
        return nil, fmt.Errorf("Error reading BPM: %v", err)
    }

    logger.Printf("BPM: %d", bpm)

    // number of bytes in the pattern order data
    orderLength := headerSize - 20

    limitReader := io.LimitReader(reader, int64(orderLength))

    var orderData []byte

    reader = bufio.NewReader(limitReader)
    for {
        pattern, err := reader.ReadByte()
        if err != nil {
            if err == io.EOF {
                break
            }
            return nil, fmt.Errorf("Error reading pattern order: %v", err)
        }
        orderData = append(orderData, pattern)
    }

    if len(orderData) < int(songLength) {
        return nil, fmt.Errorf("truncated pattern order: got %d entries, want %d", len(orderData), songLength)
    }
    orderData = orderData[:songLength]

    // Missing pattern slots are played as empty 64-row patterns.
    logger.Printf("Pattern Order Data: %v", orderData)

    // pattern data
    reader_.Seek(int64(headerSize + 60), io.SeekStart)

    reader = bufio.NewReader(reader_)

    var patterns []Pattern

    for i := range patternCount {
        pattern, err := readPattern(logger, reader, maximumFileSize, int(i))
        if err != nil {
            return nil, fmt.Errorf("Error reading pattern %d: %v", i, err)
        }
        patterns = append(patterns, pattern)

        if logger.Enabled() {
            notes := pattern.parseNotes(logger)
            logger.Printf("Pattern %d notes: %d", i, len(notes))
        }
    }

    // A trailing order that points past the stored patterns is an end
    // marker in FastTracker modules such as The Love Trap.
    for len(orderData) > 1 && int(orderData[len(orderData)-1]) >= len(patterns) {
        orderData = orderData[:len(orderData)-1]
    }
    for _, index := range orderData {
        for int(index) >= len(patterns) {
            patterns = append(patterns, Pattern{Rows: 64})
        }
    }

    var instruments []*Instrument

    for i := range instrumentCount {
        logger.Printf("Reading instrument %d", i)
        var size uint32
        err = binary.Read(reader, binary.LittleEndian, &size)
        if err != nil {
            return nil, fmt.Errorf("Error reading instrument size: %v", err)
        }
        logger.Printf("Instrument Size: %d", size)

        instrument, err := readInstrument(logger, reader, size)
        if err != nil {
            return nil, fmt.Errorf("Error reading instrument %d: %v", i, err)
        }

        instruments = append(instruments, instrument)
    }

    return &XMFile{
        Name: string(moduleName),
        Orders: orderData,
        Instruments: instruments,
        Patterns: patterns,
        Channels: int(channelCount),
        BPM: bpm,
        Tempo: tempo,
        LinearPeriods: flags & 1 != 0,
        linearPanning: usesLinearPanning(trackerName),
    }, nil
}

// These XM writers use linear stereo gains rather than FT2's square-root panning.
func usesLinearPanning(trackerName []byte) bool {
    // Some MadTracker releases put registration data after a NUL separator.
    name, _, _ := bytes.Cut(trackerName, []byte{0})
    if len(name) == 20 && bytes.HasPrefix(name, []byte("*Converted ")) && bytes.HasSuffix(name, []byte("-File*")) {
        return true // Digitrakker's XM export header.
    }
    if bytes.HasPrefix(name, []byte("DigiBooster Pro ")) {
        return true
    }
    switch string(bytes.TrimRight(name, " ")) {
    case "Skale Tracker", "Sk@le Tracker", "MadTracker 2.0", "MED2XM by J.Pynnonen", "MilkyTracker":
        // An unversioned MilkyTracker header predates FT2 panning support.
        return true
    default:
        return false
    }
}

func readPattern(logger common.Diagnostics, reader *bufio.Reader, maximumFileSize int64, patternIndex int) (Pattern, error) {
    logger.Printf("Reading pattern %d", patternIndex)

    var patternHeaderSize uint32
    err := binary.Read(reader, binary.LittleEndian, &patternHeaderSize)
    if err != nil {
        return Pattern{}, fmt.Errorf("Error reading pattern header size: %v", err)
    }
    // log.Printf("Pattern Header Size: %d", patternHeaderSize)

    if patternHeaderSize < 9 {
        return Pattern{}, fmt.Errorf("pattern header too short: %d", patternHeaderSize)
    }
    if int64(patternHeaderSize) > maximumFileSize {
        return Pattern{}, fmt.Errorf("Pattern header size exceeds maximum file size: %d > %d", patternHeaderSize, maximumFileSize)
    }

    _, err = reader.Discard(1)
    if err != nil {
        return Pattern{}, fmt.Errorf("Error discarding byte: %v", err)
    }

    var rows uint16
    err = binary.Read(reader, binary.LittleEndian, &rows)
    if err != nil {
        return Pattern{}, fmt.Errorf("Error reading rows: %v", err)
    }

    logger.Printf("Rows: %d", rows)

    if rows < 1 || rows > 256 {
        return Pattern{}, fmt.Errorf("Rows must be between 1 and 256, got %d", rows)
    }

    var packedSize uint16
    err = binary.Read(reader, binary.LittleEndian, &packedSize)
    if err != nil {
        return Pattern{}, fmt.Errorf("Error reading packed size: %v", err)
    }

    if _, err := reader.Discard(int(patternHeaderSize - 9)); err != nil {
        return Pattern{}, err
    }
    if packedSize > 0 {
        var buffer bytes.Buffer
        // patternData := make([]byte, packedSize)
        // _, err = io.ReadFull(reader, patternData)
        _, err := io.CopyN(&buffer, reader, int64(packedSize))
        if err != nil {
            return Pattern{}, fmt.Errorf("Error reading pattern data: %v", err)
        }

        return Pattern{
            Rows: rows,
            PatternData: buffer.Bytes(),
        }, nil
    } else {
        logger.Printf("Empty pattern..")
        return Pattern{Rows: rows}, nil
    }
}

func readInstrument(logger common.Diagnostics, reader_ io.Reader, instrumentHeaderSize uint32) (*Instrument, error) {
    if instrumentHeaderSize < 29 {
        return nil, fmt.Errorf("instrument header too short: %d", instrumentHeaderSize)
    }
    instrumentHeader := &io.LimitedReader{R: reader_, N: int64(instrumentHeaderSize - 4)}
    instrumentReader := bufio.NewReader(instrumentHeader)
    instrument := &Instrument{}

    name := make([]byte, 22)
    _, err := io.ReadFull(instrumentReader, name)
    if err != nil {
        return nil, fmt.Errorf("Error reading instrument name: %v", err)
    }
    name = bytes.TrimRight(name, "\x00")
    instrument.Name = string(name)
    logger.Printf("Instrument Name: '%s'", name)

    _, err = instrumentReader.Discard(1)
    if err != nil {
        return nil, fmt.Errorf("Error reading instrument type: %v", err)
    }

    var samples uint16
    err = binary.Read(instrumentReader, binary.LittleEndian, &samples)
    if err != nil {
        return nil, fmt.Errorf("Error reading sample count: %v", err)
    }

    var sampleHeaderSize uint32

    logger.Printf("Sample Count: %d", samples)
    if samples > 0 {
        err = binary.Read(instrumentReader, binary.LittleEndian, &sampleHeaderSize)
        if err != nil {
            return nil, fmt.Errorf("Error reading sample header size: %v", err)
        }
        logger.Printf("Sample Header Size: %d", sampleHeaderSize)

        if sampleHeaderSize < 40 {
            return nil, fmt.Errorf("sample header too short: %d", sampleHeaderSize)
        }
        _, err = io.ReadFull(instrumentReader, instrument.Keymap[:])
        if err != nil {
            return nil, fmt.Errorf("Error reading keymap assignments: %v", err)
        }

        // log.Printf("Keymap Assignments: %d", keymapAssignments)

        volumeEnvelopePoints := instrument.VolumeEnvelope.Points[:]
        for i := range volumeEnvelopePoints {
            err = binary.Read(instrumentReader, binary.LittleEndian, &volumeEnvelopePoints[i])
            if err != nil {
                return nil, fmt.Errorf("Error reading volume envelope points: %v", err)
            }
        }

        panningEnvelopePoints := instrument.PanEnvelope.Points[:]
        for i := range panningEnvelopePoints {
            err = binary.Read(instrumentReader, binary.LittleEndian, &panningEnvelopePoints[i])
            if err != nil {
                return nil, fmt.Errorf("Error reading panning envelope points: %v", err)
            }
        }

        volumePoints, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading volume points: %v", err)
        }
        logger.Printf("Volume Points: %d", volumePoints)

        panningPoints, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading panning points: %v", err)
        }
        logger.Printf("Panning Points: %d", panningPoints)

        volumeSustainPoint, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading volume sustain point: %v", err)
        }
        logger.Printf("Volume Sustain Point: %d", volumeSustainPoint)

        volumeLoopStart, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading volume loop start: %v", err)
        }

        logger.Printf("Volume Loop Start: %d", volumeLoopStart)

        volumeLoopEnd, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading volume loop end: %v", err)
        }

        logger.Printf("Volume Loop End: %d", volumeLoopEnd)

        panningSustainPoint, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading panning sustain point: %v", err)
        }

        logger.Printf("Panning Sustain Point: %d", panningSustainPoint)

        panningLoopStart, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading panning loop start: %v", err)
        }

        logger.Printf("Panning Loop Start: %d", panningLoopStart)

        panningLoopEnd, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading panning loop end: %v", err)
        }

        logger.Printf("Panning Loop End: %d", panningLoopEnd)

        volumeType, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading volume type: %v", err)
        }

        logger.Printf("Volume Type: %d", volumeType)

        panningType, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading panning type: %v", err)
        }

        logger.Printf("Panning Type: %d", panningType)

        vibratoType, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading vibrato type: %v", err)
        }
        logger.Printf("Vibrato Type: %d", vibratoType)

        vibratoSweep, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading vibrato sweep: %v", err)
        }
        logger.Printf("Vibrato Sweep: %d", vibratoSweep)

        vibratoDepth, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading vibrato depth: %v", err)
        }

        logger.Printf("Vibrato Depth: %d", vibratoDepth)

        vibratoRate, err := instrumentReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading vibrato rate: %v", err)
        }

        logger.Printf("Vibrato Rate: %d", vibratoRate)

        var volumeFadeOut uint16
        err = binary.Read(instrumentReader, binary.LittleEndian, &volumeFadeOut)
        if err != nil {
            return nil, fmt.Errorf("Error reading volume: %v", err)
        }

        logger.Printf("Volume: %d", volumeFadeOut)

        instrument.VolumeEnvelope = Envelope{instrument.VolumeEnvelope.Points, min(volumePoints, 12), volumeSustainPoint, volumeLoopStart, volumeLoopEnd, volumeType}
        instrument.PanEnvelope = Envelope{instrument.PanEnvelope.Points, min(panningPoints, 12), panningSustainPoint, panningLoopStart, panningLoopEnd, panningType}
        instrument.Fadeout = volumeFadeOut
        instrument.VibratoType, instrument.VibratoSweep, instrument.VibratoDepth, instrument.VibratoRate = vibratoType, vibratoSweep, vibratoDepth, vibratoRate
    }

    if _, err := io.Copy(io.Discard, instrumentReader); err != nil {
        return nil, err
    }
    if instrumentHeader.N != 0 {
        return nil, io.ErrUnexpectedEOF
    }

    var sampleData []Sample

    for range samples {
        sampleHeader := &io.LimitedReader{R: reader_, N: int64(sampleHeaderSize)}
        sampleReader := bufio.NewReader(sampleHeader)

        var sampleLength uint32
        err = binary.Read(sampleReader, binary.LittleEndian, &sampleLength)
        if err != nil {
            return nil, fmt.Errorf("Error reading sample length: %v", err)
        }

        logger.Printf("Sample Length: %d", sampleLength)

        var loopStart uint32
        err = binary.Read(sampleReader, binary.LittleEndian, &loopStart)
        if err != nil {
            return nil, fmt.Errorf("Error reading loop start: %v", err)
        }

        logger.Printf("Loop Start: %d", loopStart)

        var loopLength uint32
        err = binary.Read(sampleReader, binary.LittleEndian, &loopLength)
        if err != nil {
            return nil, fmt.Errorf("Error reading loop length: %v", err)
        }

        logger.Printf("Loop Length: %d", loopLength)

        volume, err := sampleReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading sample volume: %v", err)
        }

        logger.Printf("Sample Volume: %d", volume)

        fineTune, err := sampleReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading sample fine tune: %v", err)
        }

        logger.Printf("Sample Fine Tune: %d", fineTune)

        sampleType, err := sampleReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading sample type: %v", err)
        }

        logger.Printf("Sample Type: %d", sampleType)

        panning, err := sampleReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading sample panning: %v", err)
        }

        logger.Printf("Sample Panning: %d", panning)

        relativeNoteNumber, err := sampleReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading relative note number: %v", err)
        }

        logger.Printf("Relative Note Number: %d", relativeNoteNumber)

        compressionType, err := sampleReader.ReadByte()
        if err != nil {
            return nil, fmt.Errorf("Error reading compression type: %v", err)
        }

        logger.Printf("Compression Type: %d", compressionType)

        sampleName := make([]byte, 22)
        _, err = io.ReadFull(sampleReader, sampleName)
        if err != nil {
            return nil, fmt.Errorf("Error reading sample name: %v", err)
        }

        if _, err := io.Copy(io.Discard, sampleReader); err != nil {
            return nil, err
        }
        if sampleHeader.N != 0 {
            return nil, io.ErrUnexpectedEOF
        }
        sampleName = bytes.TrimRight(sampleName, "\x00")
        logger.Printf("Sample Name: '%s'", sampleName)

        sampleData = append(sampleData, Sample{
            Name: string(sampleName),
            Length: sampleLength,
            LoopStart: loopStart,
            LoopLength: loopLength,
            Volume: volume,
            FineTune: int8(fineTune),
            Type: sampleType,
            Panning: panning,
            RelativeNoteNumber: int8(relativeNoteNumber),
            CompressionType: compressionType,
        })
    }

    for i := range sampleData {
        sampleReader := bufio.NewReader(io.LimitReader(reader_, int64(sampleData[i].Length)))

        is8Bit := sampleData[i].Type & 0x10 == 0
        if is8Bit {
            numSamples := sampleData[i].Length
            logger.Printf("Reading 8-bit sample data for sample %d, samples %d", i, numSamples)

            var last int8 = 0
            for range numSamples {
                v, err := sampleReader.ReadByte()
                if err != nil {
                    return nil, fmt.Errorf("Error reading 8-bit sample data: %v", err)
                }

                last += int8(v)
                sampleData[i].Data = append(sampleData[i].Data, float32(last)/128.0)
            }

        } else {
            // 16-bit
            numSamples := sampleData[i].Length / 2
            sampleData[i].LoopStart /= 2
            sampleData[i].LoopLength /= 2
            logger.Printf("Reading 16-bit sample data for sample %d samples %d", i, numSamples)

            var last int16 = 0
            for range numSamples {
                var v int16
                err = binary.Read(sampleReader, binary.LittleEndian, &v)
                if err != nil {
                    return nil, fmt.Errorf("Error reading 16-bit sample data: %v", err)
                }

                last += int16(v)
                sampleData[i].Data = append(sampleData[i].Data, float32(last)/32768.0)
            }

        }

    }

    instrument.Samples = sampleData
    return instrument, nil
}
