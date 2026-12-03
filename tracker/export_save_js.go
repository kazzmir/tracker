package main

import (
	"syscall/js"
	"time"

	"github.com/kazzmir/tracker/internal/audioexport"
)

const exportSaveLabel = "Download"

func saveExport(result exportResult) (string, error) {
	mime := "audio/mpeg"
	if result.format == audioexport.Ogg {
		mime = "audio/ogg"
	}
	global := js.Global()
	data := global.Get("Uint8Array").New(len(result.data))
	js.CopyBytesToJS(data, result.data)
	blob := global.Get("Blob").New(js.ValueOf([]any{data}), js.ValueOf(map[string]any{"type": mime}))
	urls := global.Get("URL")
	url := urls.Call("createObjectURL", blob)
	document := global.Get("document")
	link := document.Call("createElement", "a")
	link.Set("href", url)
	link.Set("download", result.name)
	document.Get("body").Call("appendChild", link)
	link.Call("click")
	link.Call("remove")
	// Give the browser time to start the download before releasing its Blob.
	time.AfterFunc(30*time.Second, func() { urls.Call("revokeObjectURL", url) })
	return "Download requested", nil
}
