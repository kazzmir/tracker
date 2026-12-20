# About

A mod/s3m/xm/it tracker written in Golang and Ebiten

![tracker](./screenshot1.png)

# Online demo

https://kazzmir.itch.io/tracker

# Run

```
 $ go run ./tracker somefile.s3m
```

To play in the terminal without opening a graphical window:

```
 $ go run ./tracker -tui somefile.s3m
```

The terminal view shows song information, cyan frequency bars, and a scrolling
pattern with hexadecimal row numbers and the current row highlighted. Press `-`
or `=` to lower or raise the volume, `←` or `→` to move to the previous or next
order, `Space` to pause or resume, `r` to restart the song, or `q` to quit.
Each channel shows the note and
its hexadecimal instrument or sample ID. Press `Tab` to toggle between notes
only and notes with instrument IDs. The grid drops extra spacing before hiding
channels, so more columns fit on screen. Use `[` and `]` to scroll across the rest.
When there's room to the right of the grid, the **Instruments** box shows the
instrument or sample currently playing on each channel. Use `↑` and `↓` to scroll
the box if the list is taller than the screen.

Or render the file to a wav output
```
 $ go run ./tracker -wav output.wav somefile.s3m
```

### Skip during playback

Use the numbered rewind and fast-forward icons below the song timer to jump
backward or forward by 5, 10, 30, or 60 seconds. The controls also work while
paused. Rewinding restores a playback checkpoint saved every 15 seconds, then
runs forward to the target. Rewinding past the beginning stops at `0:00`.

### Export audio from the UI

Choose **Export Audio**, enter a duration in minutes (0.01–1000, decimals allowed),
and select **Render MP3** or **Render Ogg Vorbis**. The export starts at the
beginning, loops as needed, and uses the volume and channel mutes at the time of
export. Use **Play** to preview the encoded file, **Save** to write a new file in
the current directory, or **Download** in the browser. Click the red **×**
next to the render progress to stop and keep the audio already encoded. Closing the dialog
cancels and discards an in-progress render. Both formats use pure-Go codecs.
Long exports can take a while and use substantial memory, especially in a browser.

# Resources:

* https://modarchive.org/index.php - archive of mod/s3m files
* https://github.com/a740g/QB64-MOD-Player/blob/main/docs/FS3MDOC.TXT - technical information about s3m files
* https://github.com/a740g/QB64-MOD-Player/blob/main/docs/FMODDOC.TXT - technical information about mod files
* https://wiki.linuxaudio.org/apps/categories/mod_trackers_and_players - other trackers
