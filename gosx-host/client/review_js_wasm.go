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
	slider, clock                 js.Value
	span                          float64
	shots                         []js.Value
	audio, status, button         js.Value
	video, image, picker, current js.Value
	unit                          string
	finished                      bool
	index                         int
	playing                       bool
	version                       int
	started, elapsed              float64
	stopFrames                    func()
}

func dataNumber(node js.Value, name string) float64 {
	n, err := strconv.ParseFloat(attr(node, "data-"+name), 64)
	if err != nil || !finite(n) {
		return 0
	}
	return n
}

func mountReview(parent context.Context, root js.Value) *reviewPlayer {
	p := &reviewPlayer{eventScope: newEventScope(parent),
		audio: query(root, "[data-review-audio]"), status: query(root, "[data-review-status]"), button: query(root, "[data-review-play]"),
		video: query(root, "[data-review-video]"), image: query(root, "[data-review-image]"), picker: query(root, "[data-review-select]"), unit: "Shot"}
	if attr(root, "data-unit") == "range" {
		p.unit = "Range"
	}
	each(root, "[data-review-shot]", func(shot js.Value) {
		p.shots = append(p.shots, shot)
	})
	if len(p.shots) == 0 {
		return p
	}
	p.slider, p.clock = query(root, "[data-review-slider]"), query(root, "[data-review-clock]")
	p.on(p.slider, "input", func(js.Value) {
		if !p.current.Truthy() || p.slider.Get("disabled").Bool() {
			return
		}
		p.pause()
		p.finished = false
		p.elapsed = min(p.span, max(0, p.slider.Get("valueAsNumber").Float()))
		if attr(p.current, "data-kind") == "clip" {
			seek(p.video, dataNumber(p.current, "start")+p.elapsed)
		}
		if attr(p.audio, "src") != "" {
			seek(p.audio, dataNumber(p.current, "song-start")+p.elapsed)
		}
		p.position()
		p.showStatus()
	})
	p.video.Set("muted", true)
	p.on(p.video, "loadedmetadata", func(js.Value) {
		shot := p.current
		if !shot.Truthy() || attr(shot, "data-kind") != "clip" || attr(p.video, "src") != attr(shot, "data-review-src") {
			return
		}
		duration := p.video.Get("duration").Float()
		if finite(duration) {
			remaining := math.Max(0, duration-dataNumber(shot, "start"))
			if n := dataNumber(shot, "available"); n <= 0 || n > remaining {
				shot.Call("setAttribute", "data-available", fmt.Sprint(remaining))
				p.setSpan()
			}
		}
		seek(p.video, dataNumber(shot, "start")+p.elapsed)
	})
	p.on(p.audio, "loadedmetadata", func(js.Value) {
		if p.current.Truthy() {
			seek(p.audio, dataNumber(p.current, "song-start")+p.elapsed)
		}
	})
	p.on(p.picker, "change", func(js.Value) {
		i := p.picker.Get("selectedIndex").Int()
		if i >= 0 && i < len(p.shots) {
			p.index = i
			p.show()
		}
	})
	p.index = max(0, min(p.picker.Get("selectedIndex").Int(), len(p.shots)-1))
	p.on(p.button, "click", func(js.Value) {
		if p.playing {
			p.pause()
		} else {
			if p.finished {
				p.index = 0
				p.show()
			}
			p.play()
		}
	})
	p.on(query(root, "[data-review-prev]"), "click", func(js.Value) { p.index = max(0, p.index-1); p.show() })
	p.on(query(root, "[data-review-next]"), "click", func(js.Value) { p.index = max(0, min(len(p.shots)-1, p.index+1)); p.show() })
	p.on(js.Global(), "pagehide", func(js.Value) { p.pause() })
	if panel := closest(root, "details"); panel.Truthy() {
		p.on(panel, "toggle", func(js.Value) {
			if panel.Get("open").Bool() {
				// A fast click on Play can arrive before this toggle event.
				if !p.current.Truthy() {
					p.show()
				}
			} else {
				p.pause()
			}
		})
		if !panel.Get("open").Bool() {
			return p
		}
	}
	p.show()
	if root.Call("matches", ":target").Bool() {
		root.Call("scrollIntoView")
	}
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
	if p.video.Truthy() {
		p.video.Call("pause")
	}
	if !keepSceneAudio && p.audio.Truthy() {
		p.audio.Call("pause")
	}
	if p.button.Truthy() {
		p.button.Call("setAttribute", "aria-pressed", "false")
		setText(p.button, "Play")
	}
}

func (p *reviewPlayer) show() { p.showShot(false) }
func (p *reviewPlayer) showStatus() {
	setText(p.status, fmt.Sprintf("%s %d of %d", p.unit, p.index+1, len(p.shots)))
}
func (p *reviewPlayer) setSpan() {
	p.span = min(dataNumber(p.current, "duration"), dataNumber(p.current, "available"))
	p.slider.Set("max", max(0, p.span))
	p.slider.Set("disabled", p.span <= 0 || attr(p.current, "data-kind") == "gap")
	p.position()
}
func (p *reviewPlayer) position() {
	pos := min(p.span, max(0, p.elapsed))
	p.slider.Set("value", pos)
	text := fmt.Sprintf("%.2f / %.2f s", pos, p.span)
	p.slider.Call("setAttribute", "aria-valuetext", text)
	setText(p.clock, text)
}
func (p *reviewPlayer) showShot(keepSceneAudio bool) {
	p.pauseSources(keepSceneAudio)
	p.elapsed = 0
	p.finished = false
	if p.current.Truthy() {
		p.current.Set("hidden", true)
	}
	shot := p.shots[p.index]
	p.current = shot
	shot.Set("hidden", false)
	p.picker.Set("selectedIndex", p.index)
	kind, src := attr(shot, "data-kind"), attr(shot, "data-review-src")
	clip := kind == "clip" && src != ""
	still := kind != "clip" && src != ""
	p.video.Set("hidden", !clip)
	p.image.Set("hidden", !still)
	if clip {
		if poster := attr(shot, "data-review-poster"); poster != "" {
			p.video.Set("poster", poster)
		} else {
			p.video.Call("removeAttribute", "poster")
		}
		if attr(p.video, "src") != src {
			p.video.Set("src", src)
		}
		seek(p.video, dataNumber(shot, "start"))
	} else if attr(p.video, "src") != "" {
		p.video.Call("removeAttribute", "src")
		p.video.Call("removeAttribute", "poster")
		p.video.Call("load")
	}
	if still {
		p.image.Set("alt", p.picker.Get("selectedOptions").Index(0).Get("text").String())
		p.image.Set("src", src)
	} else {
		p.image.Call("removeAttribute", "src")
	}
	if p.audio.Truthy() {
		sound := attr(p.audio, "data-review-src")
		if attr(p.audio, "data-scene-master") == "true" {
			sound = attr(shot, "data-scene-src")
		}
		if sound != attr(p.audio, "src") {
			if sound != "" {
				p.audio.Set("preload", "metadata")
				p.audio.Set("src", sound)
			} else {
				p.audio.Call("removeAttribute", "src")
				p.audio.Call("load")
			}
		}
		if !keepSceneAudio && sound != "" {
			seek(p.audio, dataNumber(shot, "song-start"))
		}
	}
	p.setSpan()
	p.showStatus()
}

func (p *reviewPlayer) play() {
	if p.disposed || len(p.shots) == 0 {
		return
	}
	if !p.current.Truthy() || (p.elapsed > 0 && p.elapsed >= p.span) {
		p.show()
	}
	shot := p.shots[p.index]
	if p.audio.Truthy() && attr(p.audio, "data-scene-master") == "true" && attr(shot, "data-scene-src") == "" {
		setText(p.status, "Lock the performance for this scene before reviewing it.")
		return
	}
	if attr(shot, "data-kind") == "gap" {
		if p.unit == "Range" {
			setText(p.status, "Playback stopped at a gap in the assembly.")
		} else {
			setText(p.status, "Choose a take for this shot before continuing.")
		}
		return
	}
	p.playing = true
	p.button.Call("setAttribute", "aria-pressed", "true")
	version := p.version
	setText(p.button, "Pause")
	videoPromise := js.Undefined()
	// Invoke play synchronously within the user's gesture. Awaiting belongs in
	// a goroutine so the browser can continue delivering input and media events.
	if attr(shot, "data-kind") == "clip" {
		videoPromise = p.video.Call("play")
	}
	audioPromise := js.Undefined()
	if p.audio.Truthy() {
		audioPromise = p.audio.Call("play")
	}
	// Observe both rejections immediately, including when the user navigates
	// away while the second source is still buffering.
	all := js.Global().Get("Promise").Call("all", []any{videoPromise, audioPromise})
	go func() {
		if _, err := jsutil.AwaitPromiseContext(p.ctx, all); err != nil {
			if !p.disposed && p.version == version {
				p.pause()
				message := "This source could not play. Review it in the Media Library."
				if p.audio.Truthy() && (p.audio.Get("error").Truthy() || !videoPromise.Truthy()) {
					message = "Audio could not play. Check the source and try again."
				}
				setText(p.status, message)
			}
			return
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
		target, available := dataNumber(shot, "duration"), dataNumber(shot, "available")
		last := p.elapsed
		p.elapsed = max(0, (at-p.started)/1000)
		if p.audio.Truthy() {
			p.elapsed = math.Max(0, p.audio.Get("currentTime").Float()-dataNumber(shot, "song-start"))
			if p.audio.Get("ended").Bool() {
				if p.elapsed+.05 < min(target, available) {
					p.pause()
					p.position()
					setText(p.status, "The audio ends before this picture. Check the timing before continuing.")
					return
				}
				p.elapsed = target
			}
		} else if attr(shot, "data-kind") == "clip" {
			p.elapsed = max(0, p.video.Get("currentTime").Float()-dataNumber(shot, "start"))
			if p.video.Get("ended").Bool() {
				p.elapsed = available
			}
		}
		if int(last*30) != int(p.elapsed*30) || p.elapsed >= p.span {
			p.position()
		}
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
			p.finished = true
			setText(p.button, "Replay")
			setText(p.status, "Sequence complete")
		}
	}
	visibility.on(js.Global().Get("document"), "visibilitychange", func(js.Value) {
		if source.Hidden() {
			p.pause()
			return
		}
		updateFrame()
	})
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
