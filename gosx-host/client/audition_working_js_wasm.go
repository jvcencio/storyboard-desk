//go:build js && wasm

package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"syscall/js"
	"time"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
	"m31labs.dev/gosx/client/jsutil"
)

type workingAudio struct {
	blob                                  js.Value
	root, makeWAV, wav, csv, status, note js.Value
	cancel                                context.CancelFunc
	serial                                int
	name, hash                            string
	duration                              int64
}

func hideDownload(a js.Value) {
	releaseObjectURL(attr(a, "href"))
	a.Call("removeAttribute", "href")
	a.Set("hidden", true)
}
func offerDownload(a, blob js.Value, name string) {
	a.Set("download", name)
	a.Set("href", js.Global().Get("URL").Call("createObjectURL", blob).String())
	a.Set("hidden", false)
}

func (w *workingAudio) clear() {
	w.serial++
	if w.cancel != nil {
		w.cancel()
		w.cancel = nil
	}
	hideDownload(w.wav)
	hideDownload(w.csv)
	w.duration, w.name, w.hash = 0, "", ""
	w.blob = js.Undefined()
	setText(w.status, "")
	setText(w.note, "")
	w.root.Set("hidden", true)
}

func (w *workingAudio) selectTake(t *songTake) {
	w.clear()
	if t == nil || !t.wave.blob.Truthy() || !strings.HasSuffix(strings.ToLower(t.file), ".mp3") {
		return
	}
	w.root.Set("hidden", false)
	w.makeWAV.Set("hidden", false)
	tooLarge := t.duration > audition.MaxWorkingMS || t.wave.blob.Get("size").Float() > audition.MaxWaveBytes
	w.makeWAV.Set("disabled", tooLarge)
	if tooLarge {
		setText(w.status, "Use an MP3 up to 6 minutes and 64 MiB. You can still listen to this take.")
		return
	}
	setText(w.status, "Take "+t.name+" · "+t.file+" · Nothing is uploaded or added to a board.")
}

func (d *songDesk) bindWorkingAudio() {
	root := query(d.root, "[data-working-audio]")
	w := &workingAudio{root: root, makeWAV: query(root, "[data-prepare-wav]"), wav: query(root, "[data-working-wav]"), csv: query(root, "[data-working-csv]"), status: query(root, "[data-working-status]"), note: query(root, "[data-working-cues]")}
	d.working = w
	d.on(w.makeWAV, "click", func(js.Value) {
		t := d.active
		if t == nil || w.root.Get("hidden").Bool() || w.makeWAV.Get("disabled").Bool() {
			return
		}
		serial := w.serial
		ctx, cancel := context.WithTimeout(d.ctx, 2*time.Minute)
		w.cancel = cancel
		w.makeWAV.Set("disabled", true)
		setText(w.status, "Preparing "+t.file+" in this browser…")
		t.player.Call("pause")
		go func() {
			defer cancel()
			blob, ms, e := convertMP3(ctx, t.wave.blob, t.duration)
			var sum string
			if e == nil && ctx.Err() == nil {
				sum = songFingerprint(ctx, blob, "")
			}
			if d.disposed || w.serial != serial {
				return
			}
			if e != nil {
				setText(w.status, e.Error())
				w.makeWAV.Set("disabled", false)
				return
			}
			w.hash, w.duration, w.name = sum, ms, audition.WorkingName(t.file, sum)
			w.blob = blob
			d.refreshSongCopy()
			offerDownload(w.wav, blob, w.name)
			w.makeWAV.Set("hidden", true)
			setText(w.status, fmt.Sprintf("%s · %s s · %.1f MiB. Download before switching takes. Attach the WAV in Music & lyrics when ready.", w.name, audition.Seconds(ms), blob.Get("size").Float()/(1<<20)))
			d.updateWorkingSheet()
		}()
	})
}

// Cue edits update the matching download without repeating the audio conversion.
func (d *songDesk) updateWorkingSheet() {
	w, t := d.working, d.active
	if t == nil || w.duration == 0 {
		return
	}
	hideDownload(w.csv)
	switch {
	case len(t.cues) == 0:
		setText(w.note, "Add valid cues above to download their timings for this WAV.")
		return
	case t.offset >= w.duration || t.cues[len(t.cues)-1].At >= w.duration:
		setText(w.note, "A cue or picture start falls past the decoded WAV. Check timings near the end.")
		return
	}
	csv := audition.CSV(w.name, w.duration, t.offset, t.cues, d.shots, w.hash)
	blob := js.Global().Get("Blob").New([]any{csv}, map[string]any{"type": "text/csv;charset=utf-8"})
	offerDownload(w.csv, blob, strings.TrimSuffix(w.name, ".wav")+".csv")
	note := fmt.Sprintf("%d cues · picture starts at %s s. Open this CSV with the WAV and check the timing by ear.", len(t.cues), audition.Seconds(t.offset))
	if w.hash == "" {
		note += " Only the filename and length can be checked."
	}
	setText(w.note, note)
}

// Decode only a user-selected MP3, never a saved recording. Keep the large
// buffers on the browser side and transfer one small chunk at a time to Go.
func convertMP3(ctx context.Context, source js.Value, duration int64) (result js.Value, ms int64, err error) {
	unavailable := errors.New("Could not make a local WAV. Try another MP3 or use an original WAV.")
	defer func() {
		if recover() != nil {
			result, ms, err = js.Undefined(), 0, unavailable
		}
	}()
	if !source.Truthy() || duration < 1 || duration > audition.MaxWorkingMS {
		return result, 0, unavailable
	}
	data, _ := songBuffer(ctx, source, "")
	if !data.Truthy() {
		return result, 0, unavailable
	}
	const rate = audition.WorkingRate
	decoder := js.Global().Get("OfflineAudioContext").New(2, 1, rate)
	audio, e := jsutil.AwaitPromiseContext(ctx, decoder.Call("decodeAudioData", data))
	if e != nil {
		return result, 0, unavailable
	}
	n, ch := audio.Get("length").Int(), audio.Get("numberOfChannels").Int()
	if n < 1 || n > rate*audition.MaxWorkingMS/1000 || ch < 1 || ch > 2 || audio.Get("sampleRate").Int() != rate {
		return result, 0, unavailable
	}
	ms = audition.Millis(float64(n) / rate)
	if ms < 1 || math.Abs(float64(ms-duration)) > 100 {
		return result, 0, errors.New("Decoded timing differs from playback by more than 100 ms. Use an original WAV.")
	}
	constructor := js.Global().Get("Uint8Array")
	dst := constructor.New(44 + 2*n*ch)
	header := audition.PCMHeader(n, ch, rate)
	js.CopyBytesToJS(dst, header[:])
	channels := make([]js.Value, ch)
	for j := range channels {
		channels[j] = audio.Call("getChannelData", j)
	}
	const chunk = 65536
	scratch := make([]byte, chunk*4)
	pcm := make([]byte, chunk*2*ch)
	for start := 0; start < n; start += chunk {
		if e = ctx.Err(); e != nil {
			return result, 0, unavailable
		}
		frames := min(chunk, n-start)
		for j, v := range channels {
			view := constructor.New(v.Get("buffer"), v.Get("byteOffset").Int()+start*4, frames*4)
			js.CopyBytesToGo(scratch[:frames*4], view)
			audition.WriteChannel(pcm, scratch[:frames*4], j, ch)
		}
		js.CopyBytesToJS(dst.Call("subarray", 44+start*2*ch), pcm[:frames*ch*2])
		if start+chunk < n {
			time.Sleep(time.Millisecond)
		}
	}
	return js.Global().Get("Blob").New([]any{dst}, map[string]any{"type": "audio/wav"}), ms, nil
}
