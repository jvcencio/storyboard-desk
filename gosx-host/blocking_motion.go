package main

import (
	"fmt"
	"time"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/motion"
	"m31labs.dev/gosx/server"
)

const blockingMotionID = "shot-motion"

func blockingDuration(shot ProjectDocument) float64 {
	if seconds := number(shot, "duration"); finite(seconds) && seconds > 0 {
		return min(seconds, 86400)
	}
	return 5
}

func blockingMotionProgram(seconds float64, spec blockingScene, aspect string) (*motion.Program, error) {
	span := time.Duration(seconds * float64(time.Second))
	program := motion.NewProgram(blockingMotionID).WithTransport(motion.TransportOptions{
		Duration: span, Scenes: []string{".blocking-surface"},
	})
	clock := program.Playhead("shot-time")
	if plan := blockingCameraTimeline(spec, aspect, seconds); plan != nil {
		if err := plan.BindMotion(program, clock, ".blocking-surface"); err != nil {
			return nil, err
		}
	}
	if actorPlan := blockingActorTimeline(spec, seconds); actorPlan != nil {
		if err := actorPlan.BindMotion(program, clock, ".blocking-surface"); err != nil {
			return nil, err
		}
	}
	return program, nil
}

func blockingMotionControls(seconds, at float64) gosx.Node {
	control := func(action server.MotionTransportAction, text string) gosx.Node {
		return server.MotionControl(server.MotionControlProps{Transport: blockingMotionID, Action: action}, txt(text))
	}
	return cls("div", "blocking-motion", attrs("role", "group", "aria-label", "Shot playback"),
		el("label", attrs("for", "shot-playhead"), txt("Shot time")),
		el("input", attrs("id", "shot-playhead", "type", "range", "min", "0", "max", fmt.Sprint(seconds),
			"step", "any", "value", fmt.Sprint(at), "disabled", "disabled")),
		el("span", attrs("data-shot-time", "true"), txt(fmt.Sprintf("%.2f / %g s", at, seconds))),
		cls("div", "shader-actions",
			el("button", attrs("type", "button", "class", "button secondary", "data-shot-jump", "start"), txt("Jump to Start (0s)")),
			el("button", attrs("type", "button", "class", "button secondary", "data-shot-jump", "end"), txt("Jump to End")),
			control(server.MotionReplay, "Back to start"), control(server.MotionReverse, "Reverse"),
			control(server.MotionPlay, "Play"), control(server.MotionPause, "Pause")))
}
