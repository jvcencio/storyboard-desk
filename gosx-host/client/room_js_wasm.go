//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"strconv"
	"syscall/js"
	"time"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/clientwire"
	"m31labs.dev/gosx/client/browser"
	"m31labs.dev/gosx/hub/socket"
)

const (
	roomCloseEnded  = 4100
	roomReasonEnded = "room-ended"
	roomCloseFull   = 4290
	roomReasonFull  = "room-full"

	roomEndedMessage = "This live room has ended. Your local drafts are still on screen."
	roomFullMessage  = "This live room is full. Wait for a seat or save your notes locally."
)

func mountRoom(parent context.Context, root js.Value, forms *formState) func() {
	scope := newEventScope(parent)
	status := query(root, "#room-presence")
	shown, _ := strconv.Atoi(attr(root, "data-revision"))
	board := &roomBoard{eventScope: scope, doc: forms.doc, root: root, forms: forms, shown: shown, latest: shown}
	location := js.Global().Get("location")
	scheme := "ws://"
	if location.Get("protocol").String() == "https:" {
		scheme = "wss://"
	}
	eventsPath := attr(root, "data-room-events")
	address := scheme + location.Get("host").String() + eventsPath
	var current *socket.Socket
	var timer *time.Timer
	var connect func(js.Value)
	terminal := false
	delay := time.Second
	enterTerminal := func(state, message string) {
		terminal = true
		if timer != nil {
			timer.Stop()
			timer = nil
		}
		if client := current; client != nil {
			current = nil
			client.Dispose()
		}
		setText(status, message)
		root.Call("setAttribute", "data-room-state", state)
	}
	retry := func() {
		if terminal || scope.disposed {
			return
		}
		setText(status, "Reconnecting to room…")
		root.Call("setAttribute", "data-room-state", "reconnecting")
		var pending *time.Timer
		pending = time.AfterFunc(delay, func() {
			if timer == pending {
				timer = nil
				connect(js.Undefined())
			}
		})
		timer = pending
		delay = min(2*delay, 8*time.Second)
	}
	probeOrRetry := func() {
		if terminal || scope.disposed {
			return
		}
		go func() {
			resp, err := browser.Fetch(scope.ctx, browser.FetchRequest{URL: eventsPath})
			if scope.disposed || terminal {
				return
			}
			if err == nil {
				switch resp.Status {
				case 410:
					enterTerminal("ended", roomEndedMessage)
					return
				case 429, 503:
					enterTerminal("full", roomFullMessage)
					return
				}
			}
			retry()
		}()
	}
	connect = func(js.Value) {
		if terminal || current != nil || timer != nil || scope.disposed {
			return
		}
		var err error
		current, err = socket.Dial(address, socket.Callbacks{
			Message: func(message socket.Message) {
				if message.IsBinary {
					return
				}
				update, ok := clientwire.DecodeRoom(message.Text)
				if !ok {
					return
				}
				switch update.Event {
				case roomReasonEnded, "ended":
					enterTerminal("ended", roomEndedMessage)
					return
				case roomReasonFull, "full":
					enterTerminal("full", roomFullMessage)
					return
				case "board":
					delay = time.Second
					text := fmt.Sprintf("%d collaborators online", update.Connected)
					if update.Connected == 1 {
						text = "1 collaborator online"
					}
					setText(status, text)
					root.Call("setAttribute", "data-room-state", "online")
					board.latest = max(board.latest, update.Revision)
					board.refresh()
				}
			},
			Closed: func(ev socket.CloseEvent) {
				current = nil
				if scope.disposed || terminal {
					return
				}
				if ev.Reason == roomReasonEnded || ev.Code == roomCloseEnded {
					enterTerminal("ended", roomEndedMessage)
					return
				}
				if ev.Reason == roomReasonFull || ev.Code == roomCloseFull {
					enterTerminal("full", roomFullMessage)
					return
				}
				probeOrRetry()
			},
		})
		if err != nil {
			probeOrRetry()
		}
	}
	disconnect := func(js.Value) {
		if timer != nil {
			timer.Stop()
			timer = nil
		}
		if client := current; client != nil {
			current = nil
			client.Dispose()
		}
	}
	scope.on(js.Global(), "pagehide", disconnect)
	scope.on(js.Global(), "pageshow", connect)
	connect(js.Undefined())
	return func() {
		scope.Dispose()
		disconnect(js.Undefined())
	}
}
