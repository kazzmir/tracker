package main

import (
    "os"
    "os/signal"
    "log"
    "time"
    "io"
    "sync"
    "bytes"
    "errors"
    "io/fs"
    "path/filepath"
    // for discard
    // "io/ioutil"
    "flag"
    "context"
    "runtime/pprof"

    "github.com/kazzmir/tracker/it"
    "github.com/kazzmir/tracker/mod"
    "github.com/kazzmir/tracker/s3m"
    "github.com/kazzmir/tracker/xm"
    "github.com/kazzmir/tracker/data"
    "github.com/kazzmir/tracker/common"
    tracker_lib "github.com/kazzmir/tracker/lib"

    "github.com/hajimehoshi/ebiten/v2"
    "github.com/hajimehoshi/ebiten/v2/inpututil"
    "github.com/hajimehoshi/ebiten/v2/audio"

    "github.com/ebitenui/ebitenui"
)

type TrackerPlayer interface {
    UIPlayer

    Update(float32)
    NextOrder()
    PreviousOrder()
    ResetRow()
    GetCurrentOrder() int
    SetOnChangeRow(func(int))
    SetOnChangeOrder(func(int, int))
    SetOnChangeSpeed(func(int, int))
    GetChannelReaders() []io.Reader
    RenderToPCM() io.Reader
}

type System struct {
    engine *Engine
}

func (system *System) LoadSong(path string) {
    system.engine.LoadSongFromFilesystem(data.Data, "data/" + path)
}

func (system *System) GetGlobalVolume() int {
    return int(system.engine.volume * 100)
}

func (system *System) SetGlobalVolume(volume int) {
    system.engine.SetVolume(float64(volume) / 100.0)
}

func (system *System) GetFiles() []string {
    return data.ListFiles()
}

func (system *System) GetSampleRate() int {
    return system.engine.AudioContext.SampleRate()
}

func (system *System) DoPause() {
    system.engine.DoPause()
}

type Engine struct {
    Player TrackerPlayer

    AudioContext *audio.Context
    UI *ebitenui.UI
    UIHooks UIHooks

    volume float64
    fps int

    Players []*audio.Player
    preview *audio.Player
    Start sync.Once
    Paused bool
    timeline playbackTimeline
    playbackView *playbackView

    quit context.Context
    playerOptions []common.PlayerOption
}

func MakeEngine(player TrackerPlayer, audioContext *audio.Context, fps int, quit context.Context, options ...common.PlayerOption) (*Engine, error) {
    engine := &Engine{
        AudioContext: audioContext,
        fps: fps,
        volume: 0.6,
        quit: quit,
        playerOptions: options,
    }

    engine.Initialize(player)

    return engine, nil
}

func loadIT(filesystem fs.FS, path string, sampleRate int, options ...common.PlayerOption) (*it.Player, error) {
    file, err := filesystem.Open(path)
    if err != nil {
        return nil, err
    }
    defer file.Close()
    module, err := it.Load(file, options...)
    if err != nil {
        return nil, err
    }
    return it.MakePlayer(module, sampleRate, options...), nil
}

func (engine *Engine) LoadSongFromFilesystem(filesystem fs.FS, path string) {
    itPlayer, err := loadIT(filesystem, path, engine.AudioContext.SampleRate(), engine.playerOptions...)
    if err == nil {
        engine.Initialize(itPlayer)
        return
    }
    if !errors.Is(err, it.ErrNotIT) {
        log.Printf("Could not load %v: %v", path, err)
        return
    }

    loadS3m := func() (TrackerPlayer, error) {
        file, err := filesystem.Open(path)
        if err != nil {
            return nil, err
        }
        defer file.Close()

        // FIXME: use a custom seekable buffering object that only loads sections
        // of the file into memory as needed so that we abort loading a file if it
        // is not an s3m
        var buffer bytes.Buffer
        _, err = io.Copy(&buffer, file)
        if err != nil {
            return nil, err
        }

        loaded, err := s3m.Load(bytes.NewReader(buffer.Bytes()), engine.playerOptions...)
        if err != nil {
            return nil, err
        }

        return s3m.MakePlayer(loaded, engine.AudioContext.SampleRate(), engine.playerOptions...), nil
    }

    loadMod := func() (TrackerPlayer, error) {
        file, err := filesystem.Open(path)

        if err != nil {
            return nil, err
        }
        defer file.Close()

        loaded, err := mod.Load(file, engine.playerOptions...)
        if err != nil {
            return nil, err
        }

        return mod.MakePlayer(loaded, engine.AudioContext.SampleRate(), engine.playerOptions...), nil
    }

    loadXm := func() (TrackerPlayer, error) {
        file, err := filesystem.Open(path)
        if err != nil {
            return nil, err
        }
        defer file.Close()

        // FIXME: use a custom seekable buffering object that only loads sections
        // of the file into memory as needed so that we abort loading a file if it
        // is not an s3m
        var buffer bytes.Buffer
        _, err = io.Copy(&buffer, file)
        if err != nil {
            return nil, err
        }

        loaded, err := xm.Load(bytes.NewReader(buffer.Bytes()), engine.playerOptions...)
        if err != nil {
            return nil, err
        }

        return xm.MakePlayer(loaded, engine.AudioContext.SampleRate(), engine.playerOptions...), nil
    }

    player, err := loadS3m()
    if err != nil {
        player, err = loadXm()
        if err != nil {
            player, err = loadMod()
        }
    }

    if err != nil {
        log.Printf("Not a supported tracker file %v: %v", path, err)
        return
    }

    engine.Initialize(player)
}

func (engine *Engine) Initialize(player TrackerPlayer) {
    if engine.UIHooks.CloseExport != nil {
        engine.UIHooks.CloseExport()
    }
    engine.closePlaybackAudio()
    engine.Player = player
    engine.timeline = playbackTimeline{}
    engine.Paused = false
    engine.playbackView = &playbackView{TrackerPlayer: player}
    engine.UI, engine.UIHooks = makeUI(engine.playbackView, &System{engine: engine})
    engine.bindPlaybackHooks()
    engine.openPlaybackAudio()
}

func (engine *Engine) bindPlaybackHooks() {
    engine.Player.SetOnChangeRow(engine.UIHooks.UpdateRow)
    engine.Player.SetOnChangeOrder(engine.UIHooks.UpdateOrder)
    engine.Player.SetOnChangeSpeed(engine.UIHooks.UpdateSpeed)
}

func (engine *Engine) closePlaybackAudio() {
    for _, channel := range engine.Players {
        channel.Pause()
        channel.Close()
    }

    engine.Players = nil
}

// playbackPCM pads a live channel underrun with silence. The mixer expects
// progress while filling its buffer and otherwise spins on an empty read.
// Keep this at the device boundary so offline rendering still sees the actual
// number of samples produced.
type playbackPCM struct{ io.Reader }

func (pcm playbackPCM) Read(dst []byte) (int, error) {
    n, err := pcm.Reader.Read(dst)
    if err != nil {
        return n, err
    }
    clear(dst[n:])
    return len(dst), nil
}

func (engine *Engine) openPlaybackAudio() {
    for _, channel := range engine.Player.GetChannelReaders() {
        playChannel, err := engine.AudioContext.NewPlayerF32(playbackPCM{channel})
        if err != nil {
            log.Printf("Could not create audio player for channel: %v", err)
            continue
        }
        playChannel.SetBufferSize(time.Second / 20)
        playChannel.SetVolume(engine.volume)
        engine.Players = append(engine.Players, playChannel)
    }
    engine.Start = sync.Once{}
}

func (engine *Engine) SetVolume(volume float64) {
    engine.volume = volume
    for _, player := range engine.Players {
        player.SetVolume(volume)
    }
}

func (engine *Engine) LoadDroppedFiles() {
    dropped := ebiten.DroppedFiles()
    if dropped == nil {
        return
    }
    entries, err := fs.ReadDir(dropped, ".")
    if err == nil {
        for _, file := range entries {
            if file.IsDir() {
                continue
            }
            path := file.Name()
            log.Printf("Loading dropped file: %v", path)
            engine.LoadSongFromFilesystem(dropped, path)
            break
        }
    } else {
        log.Printf("Error listing files: %v", err)
    }
}

func (engine *Engine) DoPause() {
    engine.Paused = !engine.Paused
    for _, player := range engine.Players {
        if engine.Paused {
            player.Pause()
        } else {
            player.Play()
        }
    }
}

func (engine *Engine) Update() error {
    if engine.quit.Err() != nil {
        if engine.UIHooks.CloseExport != nil {
            engine.UIHooks.CloseExport()
        }
        return ebiten.Termination
    }

    engine.LoadDroppedFiles()

    keys := inpututil.AppendJustPressedKeys(nil)
    for _, key := range keys {
        if engine.UIHooks.ExportOpen != nil && engine.UIHooks.ExportOpen() {
            if key == ebiten.KeyEscape {
                engine.UIHooks.CloseExport()
            }
            break
        }
        switch key {
            case ebiten.KeyEscape, ebiten.KeyCapsLock:
                return ebiten.Termination
            case ebiten.KeySpace:
                engine.navigate(resetRow)
            case ebiten.KeyLeft:
                engine.navigate(previousOrder)
            case ebiten.KeyRight:
                engine.navigate(nextOrder)
            case ebiten.KeyL:
                if engine.UIHooks.LoadSong != nil {
                    engine.UIHooks.LoadSong()
                }
            case ebiten.KeyP:
                if engine.UIHooks.Pause != nil {
                    engine.UIHooks.Pause()
                }
            case ebiten.KeyT:
                if engine.UIHooks.ToggleOscilloscopes != nil {
                    engine.UIHooks.ToggleOscilloscopes()
                }
            case ebiten.KeyTab:
                if engine.UIHooks.ToggleMainView != nil {
                    engine.UIHooks.ToggleMainView()
                }
        }
    }

    if engine.preview != nil && !engine.preview.IsPlaying() {
        engine.stopExportPreview()
    }
    wasSeeking := engine.timeline.seeking
    if wasSeeking {
        engine.advanceSeek()
    }
    audioReady := engine.AudioContext.IsReady() && engine.preview == nil && !wasSeeking
    if audioReady && !engine.Paused {
        engine.Start.Do(func() {
            for _, player := range engine.Players {
                player.Play()
            }
        })
        if engine.Player.GetSongLength() > 0 {
            for range playbackTicksPerSecond / engine.fps {
                engine.advancePlayback()
            }
        }
    }

    if engine.UIHooks.UpdateSpectrum != nil {
        engine.UIHooks.UpdateSpectrum(audioReady && !engine.Paused, engine.volume, 1.0/float64(engine.fps))
    }
    engine.UI.Update()

    return nil
}

func (engine *Engine) Draw(screen *ebiten.Image) {
    if engine.UIHooks.RenderScopes != nil {
        engine.UIHooks.RenderScopes()
    }

    engine.UI.Draw(screen)
}

func (engine *Engine) Layout(outsideWidth, outsideHeight int) (int, int) {
    return outsideWidth, outsideHeight
}

func tryLoadS3m(path string, options ...common.PlayerOption) (*s3m.S3MFile, error) {
    file, err := os.Open(path)
    if err != nil {
        return nil, err
    }
    defer file.Close()

    return s3m.Load(file, options...)
}

func tryLoadMod(path string, options ...common.PlayerOption) (*mod.ModFile, error) {
    file, err := os.Open(path)
    if err != nil {
        return nil, err
    }
    defer file.Close()

    return mod.Load(file, options...)
}

func tryLoadXM(path string, options ...common.PlayerOption) (*xm.XMFile, error) {
    file, err := os.Open(path)
    if err != nil {
        return nil, err
    }

    defer file.Close()

    return xm.Load(file, options...)
}

func TryLoad(path string, sampleRate int, options ...common.PlayerOption) (TrackerPlayer, error) {
    // Open via an fs.FS so desktop paths and dropped files use the same IT loader.
    itPlayer, err := loadIT(os.DirFS(filepath.Dir(path)), filepath.Base(path), sampleRate, options...)
    if err == nil {
        return itPlayer, nil
    }
    if !errors.Is(err, it.ErrNotIT) {
        return nil, err
    }
    s3mFile, err := tryLoadS3m(path, options...)
    if err == nil {
        return s3m.MakePlayer(s3mFile, sampleRate, options...), nil
    }

    diagnostics := common.NewDiagnostics(options...)
    diagnostics.Printf("Unable to load s3m: %v", err)

    xmFile, err := tryLoadXM(path, options...)
    if err == nil {
        return xm.MakePlayer(xmFile, sampleRate, options...), nil
    }

    diagnostics.Printf("Unable to load xm: %v", err)

    modFile, err := tryLoadMod(path, options...)
    if err != nil {
        return nil, err
    }
    return mod.MakePlayer(modFile, sampleRate, options...), nil
}

func runGui(player TrackerPlayer, sampleRate int, quit context.Context, options ...common.PlayerOption) error {
    fps := 30

    ebiten.SetTPS(fps)
    ebiten.SetWindowSize(1200, 800)
    ebiten.SetWindowTitle("Mod Tracker")
    ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)

    audioContext := audio.NewContext(sampleRate)

    /*
    modPlayer.CurrentOrder = 0x10
    modPlayer.Channels[0].Mute = true
    modPlayer.Channels[1].Mute = true
    modPlayer.Channels[3].Mute = true
    */

    engine, err := MakeEngine(player, audioContext, fps, quit, options...)
    if err != nil {
        return err
    }

    if len(flag.Args()) == 0 {
        engine.LoadSongFromFilesystem(data.Data, "data/strshine.s3m")
    }

    return ebiten.RunGame(engine)
}

func main(){
    log.SetFlags(log.Lshortfile | log.Ldate | log.Lmicroseconds)

    log.Printf("Running")

    profile := flag.Bool("profile", false, "Enable profiling")
    wav := flag.String("wav", "", "Output wav file")
    cli := flag.Bool("cli", false, "Run in CLI mode without GUI")
    tui := flag.Bool("tui", false, "Show live playback in a terminal UI")
    rate := flag.Int("rate", 48000, "Playback and WAV sample rate in Hz")
    verbosity := flag.Int("verbosity", 0, "Loader and playback diagnostics (0: quiet, 1: verbose)")
    flag.Parse()
    options := []common.PlayerOption{common.WithVerbosity(*verbosity)}
    if *rate < 1000 || *rate > 384000 {
        log.Printf("Sample rate must be between 1000 and 384000 Hz")
        return
    }

    if *tui && (*cli || *wav != "") {
        log.Println("-tui cannot be combined with -cli or -wav")
        return
    }
    if *tui && flag.NArg() == 0 {
        log.Println("Usage: tracker -tui <module file>")
        return
    }
    if len(flag.Args()) == 0 && *wav != "" {
        log.Println("Usage: tracker [-wav <output-path>] <path to mod file>")
        return
    }

    if *profile {
        log.Println("Profiling enabled")
        f, err := os.Create("profile.out")
        if err != nil {
            log.Printf("Error creating profile file: %v", err)
            return
        }
        defer f.Close()
        pprof.StartCPUProfile(f)
        defer pprof.StopCPUProfile()
    }

    var player TrackerPlayer = &common.DummyPlayer{}
    quit, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
    defer cancel()

    sampleRate := *rate

    if len(flag.Args()) > 0 {
        path := flag.Args()[0]

        var err error
        player, err = TryLoad(path, sampleRate, options...)
        if err != nil {
            log.Printf("Error loading module: %v", err)
            return
        }
    } else {
        /*
        dataFile, name, err := data.FindMod()
        if err != nil {
            log.Printf("Error finding mod file: %v", err)
            return
        }

        modFile, err := mod.Load(dataFile)
        if err != nil {
            log.Printf("Error loading mod file: %v", err)
            return
        } else {
            log.Printf("Successfully loaded %v", name)
            log.Printf("Mod name: '%v'", modFile.Name)
            player = mod.MakePlayer(modFile, sampleRate)
        }
        dataFile.Close()
        */
    }

    if *wav != "" {
        log.Printf("Rendering to %v", *wav)

        err := tracker_lib.SaveToWav(*wav, player.RenderToPCM(), sampleRate, log.Default())
        if err != nil {
            log.Printf("Error saving to wav: %v", err)
            return
        }
    } else if *tui {
        if err := runTUI(player, sampleRate, quit); err != nil && quit.Err() == nil {
            log.Printf("Error: %v", err)
        }
    } else if *cli {
        if len(flag.Args()) == 0 {
            log.Printf("Give a mod or s3m file to play in CLI mode")
            return
        }
        err := runCli(player, sampleRate, quit)
        if err != nil {
            log.Printf("Error: %v", err)
        }
    } else {
        err := runGui(player, sampleRate, quit, options...)
        if err != nil {
            log.Printf("Error: %v", err)
        }
    }

    log.Printf("Finished")
}
