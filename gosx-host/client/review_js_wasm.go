//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"syscall/js"

	"m31labs.dev/gosx/client/browser"
	"m31labs.dev/gosx/client/jsutil"
	"m31labs.dev/gosx/game/host"
)

type reviewPlayer struct {
	*eventScope
	shots                 []js.Value
	audio, status, button js.Value
	index                 int
	playing               bool
	version               int
	started, elapsed      float64
	stopFrames            func()
}

func dataNumber(node js.Value, name string) float64 {
	n, err := strconv.ParseFloat(attr(node, "data-"+name), 64)
	if err != nil || !finite(n) {
		return 0
	}
	return n
}

func mountReview(parent context.Context, root js.Value) *reviewPlayer {
	p := &reviewPlayer{eventScope: newEventScope(parent), audio: query(root, "[data-review-audio]"), status: query(root, "[data-review-status]"), button: query(root, "[data-review-play]")}
	each(root, "[data-review-shot]", func(shot js.Value) {
		p.shots = append(p.shots, shot)
		video := query(shot, "video")
		if !video.Truthy() {
			return
		}
		video.Set("muted", true)
		metadata := func(js.Value) {
			duration := video.Get("duration").Float()
			if dataNumber(shot, "available") <= 0 && finite(duration) {
				shot.Call("setAttribute", "data-available", fmt.Sprint(math.Max(0, duration-dataNumber(shot, "start"))))
			}
			if len(p.shots) > p.index && p.shots[p.index].Equal(shot) && !p.playing {
				seek(video, dataNumber(shot, "start"))
			}
		}
		p.on(video, "loadedmetadata", metadata)
		if video.Get("readyState").Int() > 0 {
			metadata(js.Undefined())
		}
	})
	p.on(p.button, "click", func(js.Value) {
		if p.playing {
			p.pause()
		} else {
			p.play()
		}
	})
	p.on(query(root, "[data-review-prev]"), "click", func(js.Value) { p.index = max(0, p.index-1); p.show() })
	p.on(query(root, "[data-review-next]"), "click", func(js.Value) { p.index = max(0, min(len(p.shots)-1, p.index+1)); p.show() })
	p.on(js.Global(), "pagehide", func(js.Value) { p.pause() })
	p.show()
	return p
}

func (p *reviewPlayer) Dispose() {
	if p.disposed {
		return
	}
	p.pause()
	p.eventScope.Dispose()
}

func seek(media js.Value, seconds float64) {
	if !media.Truthy() {
		return
	}
	// Some WebKit versions defer seeking until metadata is available. The
	// loadedmetadata listener repeats the seek before playback starts.
	defer func() { _ = recover() }()
	media.Set("currentTime", seconds)
}

func (p *reviewPlayer) pause() { p.pauseSources(false) }
func (p *reviewPlayer) pauseSources(keepSceneAudio bool) {
	p.playing = false
	p.version++
	if p.stopFrames != nil {
		p.stopFrames()
		p.stopFrames = nil
	}
	for _, shot := range p.shots {
		if video := query(shot, "video"); video.Truthy() {
			video.Call("pause")
		}
	}
	if !keepSceneAudio && p.audio.Truthy() {
		p.audio.Call("pause")
	}
	p.button.Call("setAttribute", "aria-pressed", "false")
}

func (p *reviewPlayer) show() { p.showShot(false) }
func (p *reviewPlayer) showShot(keepSceneAudio bool) {
	p.pauseSources(keepSceneAudio)
	p.elapsed = 0
	for i, shot := range p.shots {
		shot.Set("hidden", i != p.index)
	}
	if len(p.shots) == 0 {
		setText(p.status, "Add a shot to review the sequence.")
		return
	}
	shot := p.shots[p.index]
	seek(query(shot, "video"), dataNumber(shot, "start"))
	if p.audio.Truthy() && attr(p.audio, "data-scene-master") == "true" {
		src := attr(shot, "data-scene-src")
		if src != "" && attr(p.audio, "src") != src {
			p.audio.Set("src", src)
		} else if src == "" {
			p.audio.Call("removeAttribute", "src")
			p.audio.Call("load")
		}
	}
	if !keepSceneAudio {
		seek(p.audio, dataNumber(shot, "song-start"))
	}
	setText(p.status, fmt.Sprintf("Shot %d of %d", p.index+1, len(p.shots)))
}

func (p *reviewPlayer) play() {
	if p.disposed || len(p.shots) == 0 {
		return
	}
	shot := p.shots[p.index]
	if p.audio.Truthy() && attr(p.audio, "data-scene-master") == "true" && attr(shot, "data-scene-src") == "" {
		setText(p.status, "Lock the performance for this scene before reviewing it.")
		return
	}
	if attr(shot, "data-kind") == "gap" {
		setText(p.status, "Choose a take for this shot before continuing.")
		return
	}
	p.playing = true
	p.button.Call("setAttribute", "aria-pressed", "true")
	version := p.version
	video := query(shot, "video")
	videoPromise := js.Undefined()
	// Invoke play synchronously within the user's gesture. Awaiting belongs in
	// a goroutine so the browser can continue delivering input and media events.
	if video.Truthy() {
		videoPromise = video.Call("play")
	}
	audioPromise := js.Undefined()
	if p.audio.Truthy() {
		audioPromise = p.audio.Call("play")
	}
	go func() {
		if videoPromise.Truthy() {
			if _, err := jsutil.AwaitPromiseContext(p.ctx, videoPromise); err != nil {
				if p.version == version {
					p.pause()
					setText(p.status, "This source could not play. Review it in the Media Library.")
				}
				return
			}
		}
		if audioPromise.Truthy() {
			if _, err := jsutil.AwaitPromiseContext(p.ctx, audioPromise); err != nil && !p.disposed && p.version == version {
				p.pause()
				setText(p.status, "Audio could not play. Check the source and try again.")
				return
			}
		}
		if p.disposed || p.version != version || !p.playing {
			return
		}
		p.started = browser.Now() - p.elapsed*1000
		p.trackFrames(shot)
	}()
}

func (p *reviewPlayer) trackFrames(shot js.Value) {
	source := host.NewFrameSourceJS()
	visibility := newEventScope(p.ctx)
	var frame int
	var pending bool
	cancelFrame := func() {
		if pending {
			source.CancelFrame(frame)
			pending = false
		}
	}
	var step func(float64)
	updateFrame := func() {
		if source.Hidden() {
			cancelFrame()
		} else if !pending {
			frame = source.RequestFrame(step)
			pending = true
		}
	}
	step = func(at float64) {
		pending = false
		if source.Hidden() {
			return
		}
		p.elapsed = (at - p.started) / 1000
		if p.audio.Truthy() && attr(p.audio, "data-scene-master") == "true" {
			p.elapsed = math.Max(0, p.audio.Get("currentTime").Float()-dataNumber(shot, "song-start"))
			if p.audio.Get("ended").Bool() && p.elapsed+.05 >= dataNumber(shot, "duration") {
				p.elapsed = dataNumber(shot, "duration")
			}
		}
		target, available := dataNumber(shot, "duration"), dataNumber(shot, "available")
		if p.elapsed < math.Min(target, available) {
			updateFrame()
			return
		}
		if available+.05 < target {
			p.pause()
			setText(p.status, fmt.Sprintf("This take leaves %.2f seconds of missing coverage. Choose another range or advance manually.", target-available))
		} else if p.index+1 < len(p.shots) {
			next := p.shots[p.index+1]
			keep := attr(shot, "data-scene-src") != "" && attr(shot, "data-scene-src") == attr(next, "data-scene-src") && math.Abs(dataNumber(shot, "song-start")+target-dataNumber(next, "song-start")) < .001
			p.index++
			p.showShot(keep)
			p.play()
		} else {
			p.pause()
			setText(p.status, "Sequence complete")
		}
	}
	visibility.on(js.Global().Get("document"), "visibilitychange", func(js.Value) { updateFrame() })
	p.stopFrames = func() {
		visibility.Dispose()
		cancelFrame()
	}
	updateFrame()
}

// The side-by-side clip is already synchronized. Jump and step in the native
// frame clock of the two cuts without introducing a second playback timer.
func mountCutComparison(parent context.Context, root js.Value) func() {
	scope := newEventScope(parent)
	video := query(root, "video")
	start, end, fps := int(dataNumber(root, "start")), int(dataNumber(root, "end")), int(dataNumber(root, "fps"))
	display := query(root, "[data-compare-time]")
	frame := func() int {
		return min(end-1, max(start, start+int(math.Floor(video.Get("currentTime").Float()*float64(fps)+0.00001))))
	}
	refresh := func(js.Value) {
		n := frame()
		ms := (n*1000 + fps/2) / fps
		setText(display, fmt.Sprintf("%d:%02d.%03d · frame %d", ms/60000, ms/1000%60, ms%1000, n))
	}
	ready := func(js.Value) {
		each(root, "[data-step], [data-compare-frame]", func(b js.Value) { b.Set("disabled", false) })
		refresh(js.Undefined())
	}
	jump := func(n int) {
		video.Call("pause")
		// Seek a fraction inside the target frame to avoid decoder rounding at its edge.
		seek(video, (float64(min(end-1, max(start, n))-start)+0.1)/float64(fps))
	}
	each(root, "[data-compare-frame]", func(b js.Value) { scope.on(b, "click", func(js.Value) { jump(int(dataNumber(b, "compare-frame"))) }) })
	each(root, "[data-step]", func(b js.Value) { scope.on(b, "click", func(js.Value) { jump(frame() + int(dataNumber(b, "step"))) }) })
	scope.on(video, "loadedmetadata", ready)
	scope.on(video, "timeupdate", refresh)
	scope.on(video, "seeked", refresh)
	if video.Get("readyState").Int() > 0 {
		ready(js.Undefined())
	}
	return scope.Dispose
}
