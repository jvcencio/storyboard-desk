//go:build js && wasm

package main

import (
	"context"
	"encoding/hex"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
	"m31labs.dev/gosx/client/jsutil"
)

// A picked file or click track stays in its original Blob. The only server
// sources here are the local saved media and sample routes, without redirects.
func songBuffer(ctx context.Context, blob js.Value, src string) (data js.Value, tooLarge bool) {
	defer func() {
		if recover() != nil {
			data = js.Undefined()
		}
	}()
	source := blob
	if blob.Truthy() {
		if blob.Get("size").Float() > audition.MaxWaveBytes {
			return js.Undefined(), true
		}
	} else {
		if !strings.HasPrefix(src, "/media/") && !strings.HasPrefix(src, "/lab-audio/") {
			return js.Undefined(), false
		}
		res, e := jsutil.AwaitPromiseContext(ctx, js.Global().Call("fetch", src, map[string]any{"mode": "same-origin", "redirect": "error"}))
		if e != nil || !res.Get("ok").Bool() {
			return js.Undefined(), false
		}
		size, e := strconv.ParseInt(res.Get("headers").Call("get", "Content-Length").String(), 10, 64)
		if e != nil || size < 1 || size > audition.MaxWaveBytes {
			res.Get("body").Call("cancel")
			return js.Undefined(), size > audition.MaxWaveBytes
		}
		source = res
	}
	data, e := jsutil.AwaitPromiseContext(ctx, source.Call("arrayBuffer"))
	if e != nil || data.Get("byteLength").Float() > audition.MaxWaveBytes {
		return js.Undefined(), false
	}
	return data, false
}

func songFingerprint(ctx context.Context, blob js.Value, src string) (sum string) {
	defer func() {
		if recover() != nil {
			sum = ""
		}
	}()
	crypto := js.Global().Get("crypto").Get("subtle")
	if !crypto.Truthy() {
		return ""
	}
	buffer, _ := songBuffer(ctx, blob, src)
	if !buffer.Truthy() {
		return ""
	}
	hash, e := jsutil.AwaitPromiseContext(ctx, crypto.Call("digest", "SHA-256", buffer))
	if e != nil || hash.Get("byteLength").Int() != 32 {
		return ""
	}
	var bytes [32]byte
	js.CopyBytesToGo(bytes[:], js.Global().Get("Uint8Array").New(hash))
	return hex.EncodeToString(bytes[:])
}

func (d *songDesk) checkSongFile(t *songTake) {
	t.checking = true
	generation, blob, src := t.wave.generation, t.wave.blob, attr(t.player, "src")
	go func() {
		ctx, cancel := context.WithTimeout(d.ctx, 20*time.Second)
		defer cancel()
		sum := songFingerprint(ctx, blob, src)
		if d.disposed || generation != t.wave.generation {
			return
		}
		t.checking, t.fingerprint = false, sum
		d.refreshComparison()
		if d.active == t {
			d.refreshSongCopy()
			query(d.root, "[data-cue-file]").Set("disabled", false)
			if len(t.cues) > 0 {
				d.offerSheet(t)
			}
		}
	}()
}
