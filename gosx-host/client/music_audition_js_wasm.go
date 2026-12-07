//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"syscall/js"
)

type musicAuditionController struct {
	*eventScope
	doc          js.Value
	audio        js.Value
	svg          js.Value
	playhead     js.Value
	readout      js.Value
	duration     float64
	stopAtSecond float64
	activeLabel  string
	activeButton js.Value
}

func mountMusicAudition(ctx context.Context, doc js.Value) *musicAuditionController {
	audio := query(doc, "[data-soundtrack-player]")
	if !audio.Truthy() {
		return nil
	}
	ctrl := &musicAuditionController{
		eventScope:   newEventScope(ctx),
		doc:          doc,
		audio:        audio,
		svg:          query(doc, "[data-waveform-svg]"),
		playhead:     query(doc, "[data-waveform-playhead]"),
		readout:      query(doc, "[data-waveform-readout]"),
		stopAtSecond: -1,
	}
	if ctrl.svg.Truthy() {
		if d, err := strconv.ParseFloat(attr(ctrl.svg, "data-duration-seconds"), 64); err == nil && d > 0 {
			ctrl.duration = d
		}
		ctrl.on(ctrl.svg, "click", func(e js.Value) {
			ctrl.seekFromWaveformClick(e)
		})
	}
	ctrl.on(doc, "click", func(e js.Value) {
		btn := closest(e.Get("target"), "[data-audition-start]")
		if !btn.Truthy() || btn.Get("disabled").Bool() {
			return
		}
		ctrl.toggleSectionAudition(btn)
	})
	ctrl.on(audio, "loadedmetadata", func(js.Value) {
		if d := audio.Get("duration").Float(); !math.IsNaN(d) && !math.IsInf(d, 0) && d > 0 {
			ctrl.duration = d
		}
		ctrl.syncVisuals()
	})
	ctrl.on(audio, "timeupdate", func(js.Value) {
		now := audio.Get("currentTime").Float()
		if ctrl.stopAtSecond >= 0 && now >= ctrl.stopAtSecond {
			audio.Call("pause")
			audio.Set("currentTime", ctrl.stopAtSecond)
			ctrl.clearActiveButton()
		}
		ctrl.syncVisuals()
	})
	ctrl.on(audio, "pause", func(js.Value) {
		if ctrl.stopAtSecond >= 0 && audio.Get("currentTime").Float() >= ctrl.stopAtSecond-0.02 {
			ctrl.clearActiveButton()
		}
		ctrl.syncVisuals()
	})
	ctrl.on(audio, "ended", func(js.Value) {
		ctrl.clearActiveButton()
		ctrl.syncVisuals()
	})
	return ctrl
}

func (c *musicAuditionController) clearActiveButton() {
	c.stopAtSecond = -1
	c.activeLabel = ""
	if c.activeButton.Truthy() {
		c.activeButton.Call("setAttribute", "aria-pressed", "false")
		setText(c.activeButton, "▶ Play")
		if row := closest(c.activeButton, "tr"); row.Truthy() {
			row.Get("classList").Call("remove", "is-playing")
		}
		c.activeButton = js.Undefined()
	}
}

func (c *musicAuditionController) toggleSectionAudition(btn js.Value) {
	if c.activeButton.Truthy() && c.activeButton.Equal(btn) && !c.audio.Get("paused").Bool() {
		c.audio.Call("pause")
		c.clearActiveButton()
		c.syncVisuals()
		return
	}
	c.clearActiveButton()
	start, err1 := strconv.ParseFloat(attr(btn, "data-audition-start"), 64)
	end, err2 := strconv.ParseFloat(attr(btn, "data-audition-end"), 64)
	if err1 != nil || math.IsNaN(start) || start < 0 {
		return
	}
	if err2 == nil && end > start {
		c.stopAtSecond = end
	}
	c.activeLabel = attr(btn, "data-audition-label")
	c.activeButton = btn
	btn.Call("setAttribute", "aria-pressed", "true")
	setText(btn, "■ Stop")
	if row := closest(btn, "tr"); row.Truthy() {
		row.Get("classList").Call("add", "is-playing")
	}
	c.audio.Set("currentTime", start)
	c.audio.Call("play")
	c.syncVisuals()
}

func (c *musicAuditionController) seekFromWaveformClick(e js.Value) {
	dur := c.effectiveDuration()
	if dur <= 0 || !c.svg.Truthy() {
		return
	}
	rect := c.svg.Call("getBoundingClientRect")
	width := rect.Get("width").Float()
	if width <= 0 {
		return
	}
	// Map clientX into the SVG plot region (x = 12..948 inside viewBox 0..960).
	relX := (e.Get("clientX").Float() - rect.Get("left").Float()) / width
	svgX := relX * 960.0
	ratio := (svgX - 12.0) / 936.0
	if ratio < 0 {
		ratio = 0
	} else if ratio > 1 {
		ratio = 1
	}
	c.clearActiveButton()
	target := ratio * dur
	c.audio.Set("currentTime", target)
	if c.audio.Get("paused").Bool() {
		c.audio.Call("play")
	}
	c.syncVisuals()
}

func (c *musicAuditionController) effectiveDuration() float64 {
	if d := c.audio.Get("duration").Float(); !math.IsNaN(d) && !math.IsInf(d, 0) && d > 0 {
		return d
	}
	return c.duration
}

func (c *musicAuditionController) syncVisuals() {
	dur := c.effectiveDuration()
	now := c.audio.Get("currentTime").Float()
	if math.IsNaN(now) || now < 0 {
		now = 0
	}
	if c.playhead.Truthy() && dur > 0 {
		ratio := now / dur
		if ratio < 0 {
			ratio = 0
		} else if ratio > 1 {
			ratio = 1
		}
		x := fmt.Sprintf("%.2f", 12.0+ratio*936.0)
		c.playhead.Call("setAttribute", "x1", x)
		c.playhead.Call("setAttribute", "x2", x)
	}
	if c.readout.Truthy() && dur > 0 {
		state := "Paused"
		if !c.audio.Get("paused").Bool() {
			state = "Playing"
		}
		msg := fmt.Sprintf("%s · %.2fs / %.2fs", state, now, dur)
		if c.activeLabel != "" {
			msg = fmt.Sprintf("%s %s · %.2fs / %.2fs", state, c.activeLabel, now, dur)
		}
		setText(c.readout, msg)
	}
}
