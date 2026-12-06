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

const (
	driftResyncThresholdSeconds = 0.080 // re-align audio/video when drift exceeds 80ms
	driftResyncMinIntervalMs    = 250.0
)

// activeReviewPlayer enforces single active playback across pages with
// multiple [data-review] players (such as Song Sections) so audio never overlaps.
var activeReviewPlayer *reviewPlayer

type reviewPlayer struct {
	*eventScope
	shots                       []js.Value
	markers                     []js.Value
	speedButtons                []js.Value
	shotStarts                  []float64
	totalDuration               float64
	audio, status, button       js.Value
	scrub, timecode             js.Value
	rate                        float64
	index                       int
	playing                     bool
	version                     int
	segmentStart, segmentBase   float64
	elapsed                     float64
	lastResyncAt                float64
	stopFrames                  func()
}

func dataNumber(node js.Value, name string) float64 {
	n, err := strconv.ParseFloat(attr(node, "data-"+name), 64)
	if err != nil || !finite(n) {
		return 0
	}
	return n
}

func formatClientTimecode(seconds float64) string {
	if seconds < 0 || !finite(seconds) {
		seconds = 0
	}
	totalFrames := int(math.Floor(seconds*24 + 1e-6))
	frames := totalFrames % 24
	totalSec := totalFrames / 24
	mins := totalSec / 60
	secs := totalSec % 60
	return fmt.Sprintf("%02d:%02d.%02d", mins, secs, frames)
}

func mountReview(parent context.Context, root js.Value) *reviewPlayer {
	p := &reviewPlayer{
		eventScope: newEventScope(parent),
		audio:      query(root, "[data-review-audio]"),
		status:     query(root, "[data-review-status]"),
		button:     query(root, "[data-review-play]"),
		scrub:      query(root, "[data-review-scrub]"),
		timecode:   query(root, "[data-review-timecode]"),
		rate:       1.0,
	}
	offset := 0.0
	each(root, "[data-review-shot]", func(shot js.Value) {
		p.shots = append(p.shots, shot)
		p.shotStarts = append(p.shotStarts, offset)
		offset += math.Max(0, dataNumber(shot, "duration"))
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
				seek(video, dataNumber(shot, "start")+p.elapsed)
			}
		}
		p.on(video, "loadedmetadata", metadata)
		if video.Get("readyState").Int() > 0 {
			metadata(js.Undefined())
		}
	})
	p.totalDuration = offset
	if p.scrub.Truthy() {
		p.scrub.Call("setAttribute", "max", fmt.Sprintf("%.3f", p.totalDuration))
		p.on(p.scrub, "input", func(js.Value) {
			raw := p.scrub.Get("value").String()
			target, err := strconv.ParseFloat(raw, 64)
			if err != nil || !finite(target) {
				return
			}
			p.scrubTo(target)
		})
	}
	each(root, "[data-review-jump]", func(btn js.Value) {
		p.markers = append(p.markers, btn)
		idx, err := strconv.Atoi(attr(btn, "data-review-jump"))
		if err != nil {
			return
		}
		p.on(btn, "click", func(js.Value) {
			if idx >= 0 && idx < len(p.shots) {
				p.index = idx
				p.show()
			}
		})
	})
	each(root, "[data-review-speed]", func(btn js.Value) {
		p.speedButtons = append(p.speedButtons, btn)
		rate, err := strconv.ParseFloat(attr(btn, "data-review-speed"), 64)
		if err != nil || !finite(rate) || rate <= 0 {
			return
		}
		p.on(btn, "click", func(js.Value) {
			p.setRate(rate)
		})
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
	p.syncSpeedUI()
	p.show()
	return p
}

func (p *reviewPlayer) Dispose() {
	if p.disposed {
		return
	}
	p.pause()
	if activeReviewPlayer == p {
		activeReviewPlayer = nil
	}
	p.eventScope.Dispose()
}

func seek(media js.Value, seconds float64) {
	if !media.Truthy() || !finite(seconds) {
		return
	}
	if seconds < 0 {
		seconds = 0
	}
	// Some WebKit versions defer seeking until metadata is available. The
	// loadedmetadata listener repeats the seek before playback starts.
	defer func() { _ = recover() }()
	media.Set("currentTime", seconds)
}

func setPlaybackRate(media js.Value, rate float64) {
	if !media.Truthy() || !finite(rate) || rate <= 0 {
		return
	}
	defer func() { _ = recover() }()
	media.Set("playbackRate", rate)
}

func (p *reviewPlayer) setRate(rate float64) {
	if !finite(rate) || rate <= 0 {
		return
	}
	if p.playing {
		now := browser.Now()
		p.elapsed = p.segmentBase + ((now-p.segmentStart)/1000)*p.rate
		p.segmentBase = p.elapsed
		p.segmentStart = now
	}
	p.rate = rate
	p.syncSpeedUI()
	if len(p.shots) > p.index {
		setPlaybackRate(query(p.shots[p.index], "video"), p.rate)
	}
	setPlaybackRate(p.audio, p.rate)
}

func (p *reviewPlayer) syncSpeedUI() {
	for _, btn := range p.speedButtons {
		val, err := strconv.ParseFloat(attr(btn, "data-review-speed"), 64)
		active := err == nil && math.Abs(val-p.rate) < 0.01
		if active {
			btn.Call("setAttribute", "aria-pressed", "true")
			btn.Set("className", "button primary")
		} else {
			btn.Call("setAttribute", "aria-pressed", "false")
			btn.Set("className", "button secondary")
		}
	}
}

func (p *reviewPlayer) syncMarkerUI() {
	for i, btn := range p.markers {
		if i == p.index {
			btn.Call("setAttribute", "aria-current", "step")
			btn.Set("className", "button primary")
		} else {
			btn.Call("setAttribute", "aria-current", "false")
			btn.Set("className", "button secondary")
		}
	}
}

func (p *reviewPlayer) sequenceTime() float64 {
	if len(p.shotStarts) == 0 || p.index < 0 || p.index >= len(p.shotStarts) {
		return 0
	}
	t := p.shotStarts[p.index] + p.elapsed
	if t < 0 {
		return 0
	}
	if t > p.totalDuration {
		return p.totalDuration
	}
	return t
}

func (p *reviewPlayer) syncTimelineUI() {
	seqTime := p.sequenceTime()
	if p.scrub.Truthy() {
		p.scrub.Set("value", fmt.Sprintf("%.3f", seqTime))
	}
	setText(p.timecode, formatClientTimecode(seqTime)+" / "+formatClientTimecode(p.totalDuration))
}

func (p *reviewPlayer) scrubTo(target float64) {
	if p.disposed || len(p.shots) == 0 {
		return
	}
	wasPlaying := p.playing
	if target < 0 {
		target = 0
	}
	if target > p.totalDuration {
		target = p.totalDuration
	}
	idx := 0
	for i := range p.shots {
		if target >= p.shotStarts[i]-1e-6 {
			idx = i
		}
	}
	shot := p.shots[idx]
	dur := math.Max(0, dataNumber(shot, "duration"))
	offset := target - p.shotStarts[idx]
	if offset < 0 {
		offset = 0
	}
	if offset > dur {
		offset = dur
	}
	p.pause()
	p.index = idx
	p.elapsed = offset
	for i, s := range p.shots {
		s.Set("hidden", i != p.index)
	}
	available := dataNumber(shot, "available")
	videoOffset := offset
	if available > 0 && videoOffset > available {
		videoOffset = available
	}
	seek(query(shot, "video"), dataNumber(shot, "start")+videoOffset)
	if p.audio.Truthy() && attr(p.audio, "data-scene-master") == "true" {
		src := attr(shot, "data-scene-src")
		if src != "" && attr(p.audio, "src") != src {
			p.audio.Set("src", src)
		} else if src == "" {
			p.audio.Call("removeAttribute", "src")
			p.audio.Call("load")
		}
	}
	seek(p.audio, dataNumber(shot, "song-start")+offset)
	p.syncMarkerUI()
	p.syncTimelineUI()
	setText(p.status, fmt.Sprintf("Shot %d of %d", p.index+1, len(p.shots)))
	if wasPlaying && attr(shot, "data-kind") != "gap" && offset+0.02 < math.Min(dur, available) {
		p.play()
	}
}

func (p *reviewPlayer) pause() { p.pauseSources(false) }
func (p *reviewPlayer) pauseSources(keepSceneAudio bool) {
	p.playing = false
	if activeReviewPlayer == p {
		activeReviewPlayer = nil
	}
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
	p.syncMarkerUI()
	p.syncTimelineUI()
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
	target, available := dataNumber(shot, "duration"), dataNumber(shot, "available")
	if p.elapsed >= math.Min(target, available) {
		p.elapsed = 0
		seek(query(shot, "video"), dataNumber(shot, "start"))
		seek(p.audio, dataNumber(shot, "song-start"))
		p.syncTimelineUI()
	}
	if activeReviewPlayer != nil && activeReviewPlayer != p {
		activeReviewPlayer.pause()
	}
	activeReviewPlayer = p
	p.playing = true
	p.button.Call("setAttribute", "aria-pressed", "true")
	version := p.version
	video := query(shot, "video")
	setPlaybackRate(video, p.rate)
	setPlaybackRate(p.audio, p.rate)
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
		now := browser.Now()
		p.segmentBase = p.elapsed
		p.segmentStart = now
		p.lastResyncAt = now
		p.trackFrames(shot)
	}()
}

func (p *reviewPlayer) resyncDrift(shot js.Value, nowMs float64) {
	if nowMs-p.lastResyncAt < driftResyncMinIntervalMs {
		return
	}
	resynced := false
	if p.audio.Truthy() && !p.audio.Get("paused").Bool() && p.audio.Get("readyState").Int() >= 2 {
		expectedAudio := dataNumber(shot, "song-start") + p.elapsed
		actualAudio := p.audio.Get("currentTime").Float()
		audioDuration := p.audio.Get("duration").Float()
		if finite(actualAudio) && math.Abs(actualAudio-expectedAudio) > driftResyncThresholdSeconds {
			if !finite(audioDuration) || expectedAudio < audioDuration {
				seek(p.audio, expectedAudio)
				resynced = true
			}
		}
	}
	if video := query(shot, "video"); video.Truthy() && !video.Get("paused").Bool() && video.Get("readyState").Int() >= 2 {
		start := dataNumber(shot, "start")
		available := dataNumber(shot, "available")
		expectedVideo := start + p.elapsed
		actualVideo := video.Get("currentTime").Float()
		if finite(actualVideo) && math.Abs(actualVideo-expectedVideo) > driftResyncThresholdSeconds {
			if available <= 0 || expectedVideo < start+available {
				seek(video, expectedVideo)
				resynced = true
			}
		}
	}
	if resynced {
		p.lastResyncAt = nowMs
	}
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
		p.elapsed = p.segmentBase + ((at-p.segmentStart)/1000)*p.rate
		if p.audio.Truthy() && attr(p.audio, "data-scene-master") == "true" {
			p.elapsed = math.Max(0, p.audio.Get("currentTime").Float()-dataNumber(shot, "song-start"))
			if p.audio.Get("ended").Bool() && p.elapsed+.05 >= dataNumber(shot, "duration") {
				p.elapsed = dataNumber(shot, "duration")
			}
		} else {
			p.resyncDrift(shot, at)
		}
		p.syncTimelineUI()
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
			p.elapsed = target
			p.syncTimelineUI()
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
