//go:build js && wasm

package main

import (
	"math"
	"syscall/js"

	"m31labs.dev/gosx/client/jsutil"
)

// The audio clock owns the cut. Decoding a late clip must never delay the
// music or shift the next shot. Stills remain underneath the shared player.
type songMotion struct {
	video, status            js.Value
	enabled, failed, playing bool
	cut, version             int
	in, out                  float64
	lastSeek                 float64
	message                  string
}

func (m *songMotion) label(s string) {
	if s != m.message {
		setText(m.status, s)
		m.message = s
	}
}

func (m *songMotion) stop() {
	if m.playing {
		m.version++
		m.playing = false
		m.video.Call("pause")
	}
}

func (m *songMotion) clear() {
	m.stop()
	m.version++
	m.cut = -2
	m.lastSeek = -1
	m.failed = false
	m.video.Set("hidden", true)
	if attr(m.video, "src") != "" {
		m.video.Call("removeAttribute", "src")
		m.video.Call("load")
	}
}

func (d *songDesk) bindMotion() {
	video := query(d.root, "[data-song-video]")
	if !video.Truthy() {
		return
	}
	m := &songMotion{video: video, status: query(d.root, "[data-motion-status]"), cut: -2}
	d.motion = m
	video.Set("muted", true)
	toggle := query(d.root, "[data-motion-toggle]")
	m.enabled = query(d.root, "[data-audition-master]").Truthy()
	toggle.Set("checked", m.enabled)
	d.on(toggle, "change", func(js.Value) {
		m.enabled = toggle.Get("checked").Bool()
		m.clear()
		if m.enabled {
			d.syncMotion()
		} else {
			m.label("Stills only")
		}
	})
	for _, event := range []string{"loadedmetadata", "loadeddata", "seeked", "canplay", "error", "ended"} {
		d.on(video, event, func(js.Value) { d.syncMotion() })
	}
}

func (d *songDesk) syncMotion() {
	m := d.motion
	if !m.enabled {
		return
	}
	v := m.video
	if d.cut != m.cut {
		m.clear()
		m.cut = d.cut
		if d.cut < 0 || d.cut >= len(d.shots) {
			m.label("Outside picture")
			return
		}
		o := d.picker.Get("options").Index(d.cut)
		path := attr(o, "data-motion")
		if path == "" {
			m.label("No timed clip")
			return
		}
		m.in, m.out = dataNumber(o, "in"), dataNumber(o, "out")
		v.Set("src", path)
		m.label("Loading clip…")
	}
	if d.cut < 0 || d.cut >= len(d.shots) || attr(v, "src") == "" {
		return
	}
	hide := func(label string) {
		m.stop()
		v.Set("hidden", true)
		m.label(label)
	}
	if m.failed || v.Get("error").Truthy() {
		hide("Clip unavailable")
		return
	}
	at := m.in + float64(d.picture-d.shots[d.cut].Start)/1000
	if at >= m.out || (finite(v.Get("duration").Float()) && at >= v.Get("duration").Float()) {
		hide("Clip ended before cut")
		return
	}
	if v.Get("readyState").Int() < 1 {
		return
	}
	playing := d.active != nil && !d.active.player.Get("paused").Bool() && d.active.player.Get("readyState").Int() >= 3
	if d.rehearsing() {
		player := d.rehearsal.player
		playing = !player.Get("paused").Bool() && player.Get("readyState").Int() >= 3 && !player.Get("seeking").Bool()
	}
	if !playing {
		m.stop()
	}
	tolerance := 0.005
	if playing {
		tolerance = .1
	}
	// A fragmented MP4 can begin with a positive presentation timestamp.
	// Chrome clamps a seek to the first frame. Repeating that same request
	// on every seeked event would keep a paused preview hidden forever.
	if m.lastSeek != at {
		m.lastSeek = -1
	}
	if !v.Get("seeking").Bool() && m.lastSeek != at && math.Abs(v.Get("currentTime").Float()-at) > tolerance {
		m.lastSeek = at
		seek(v, at)
	}
	if v.Get("readyState").Int() < 2 || v.Get("seeking").Bool() {
		v.Set("hidden", true)
		return
	}
	v.Set("hidden", false)
	m.label("Selected clip · Muted")
	if !playing || m.playing {
		return
	}
	m.playing = true
	version := m.version
	promise := v.Call("play")
	go func() {
		if _, e := jsutil.AwaitPromiseContext(d.ctx, promise); e != nil && !d.disposed && m.version == version {
			m.failed = true
			d.syncMotion()
		}
	}()
}
