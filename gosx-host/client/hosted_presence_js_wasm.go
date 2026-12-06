//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"m31labs.dev/gosx/hub/socket"
)

type hostedPeer struct {
	ID   string
	Name string
	Role string
	Shot string
}

type hostedPresenceClient struct {
	*eventScope
	doc           js.Value
	bar           js.Value
	presenceEl    js.Value
	address       string
	selfName      string
	knownRevision int
	focusedShot   string
	lastSentShot  string

	current *socket.Socket
	timer   *time.Timer
	delay   time.Duration
}

func mountHostedPresence(parent context.Context, doc js.Value) *hostedPresenceClient {
	hp := &hostedPresenceClient{
		eventScope: newEventScope(parent),
		doc:        doc,
		delay:      time.Second,
	}
	bar := query(doc, "#collaborator-presence-bar[data-hosted-events]")
	if !bar.Truthy() {
		return hp
	}
	eventsPath := strings.TrimSpace(attr(bar, "data-hosted-events"))
	if eventsPath == "" {
		return hp
	}
	location := js.Global().Get("location")
	scheme := "ws://"
	if location.Get("protocol").String() == "https:" {
		scheme = "wss://"
	}
	hp.bar = bar
	hp.presenceEl = query(bar, "#hosted-presence")
	hp.address = scheme + location.Get("host").String() + eventsPath
	hp.selfName = strings.TrimSpace(attr(bar, "data-collaborator-name"))
	hp.knownRevision, _ = strconv.Atoi(attr(bar, "data-revision"))
	hp.focusedShot = hp.detectSelectedShot(eventsPath)

	hp.on(js.Global(), "pagehide", func(js.Value) { hp.disconnect() })
	hp.on(js.Global(), "pageshow", func(js.Value) { hp.connect() })
	hp.on(doc, "click", hp.onInteraction)
	hp.on(doc, "focusin", hp.onInteraction)
	hp.on(doc, "change", hp.onSelectChange)
	hp.on(doc, "gosx:navigate", func(js.Value) { hp.updateFocus(hp.detectSelectedShot("")) })
	hp.on(js.Global(), "popstate", func(js.Value) { hp.updateFocus(hp.detectSelectedShot("")) })

	hp.connect()
	return hp
}

func (hp *hostedPresenceClient) Dispose() {
	hp.eventScope.Dispose()
	hp.disconnect()
}

func (hp *hostedPresenceClient) detectSelectedShot(fallbackURL string) string {
	search := js.Global().Get("location").Get("search").String()
	if q, err := url.ParseQuery(strings.TrimPrefix(search, "?")); err == nil {
		if shot := strings.TrimSpace(q.Get("shot")); shot != "" {
			return shot
		}
	}
	if input := query(hp.doc, `#shot-editor input[name="shot"]`); input.Truthy() {
		if shot := strings.TrimSpace(input.Get("value").String()); shot != "" {
			return shot
		}
	}
	if card := query(hp.doc, ".shot-card.selected[data-shot-card-id]"); card.Truthy() {
		if shot := strings.TrimSpace(attr(card, "data-shot-card-id")); shot != "" {
			return shot
		}
	}
	if fallbackURL != "" {
		if parsed, err := url.Parse(fallbackURL); err == nil {
			if shot := strings.TrimSpace(parsed.Query().Get("shot")); shot != "" {
				return shot
			}
		}
	}
	return ""
}

func (hp *hostedPresenceClient) onInteraction(e js.Value) {
	target := e.Get("target")
	if card := closest(target, ".shot-card[data-shot-card-id]"); card.Truthy() {
		hp.updateFocus(attr(card, "data-shot-card-id"))
		return
	}
	if anchor := closest(target, "a[href]"); anchor.Truthy() {
		if parsed, err := url.Parse(attr(anchor, "href")); err == nil {
			if shot := strings.TrimSpace(parsed.Query().Get("shot")); shot != "" {
				hp.updateFocus(shot)
			}
		}
	}
}

func (hp *hostedPresenceClient) onSelectChange(e js.Value) {
	sel := closest(e.Get("target"), `select[name="shot"]`)
	if !sel.Truthy() {
		return
	}
	hp.updateFocus(strings.TrimSpace(sel.Get("value").String()))
}

func (hp *hostedPresenceClient) updateFocus(shot string) {
	shot = strings.TrimSpace(shot)
	if shot == "" || shot == hp.focusedShot {
		return
	}
	hp.focusedShot = shot
	hp.sendFocus(false)
}

func (hp *hostedPresenceClient) sendFocus(force bool) {
	if hp.current == nil || hp.disposed {
		return
	}
	if !force && hp.focusedShot == hp.lastSentShot {
		return
	}
	payload := stringifyJSONValue(map[string]any{
		"event": "focus",
		"data": map[string]any{
			"shot": hp.focusedShot,
		},
	})
	if payload == "" {
		return
	}
	if err := hp.current.SendText(payload); err == nil {
		hp.lastSentShot = hp.focusedShot
	}
}

func (hp *hostedPresenceClient) connect() {
	if hp.current != nil || hp.timer != nil || hp.disposed || hp.address == "" {
		return
	}
	client, err := socket.Dial(hp.address, socket.Callbacks{
		Open: func() {
			if hp.disposed {
				return
			}
			hp.delay = time.Second
			hp.bar.Call("setAttribute", "data-hosted-state", "online")
			hp.sendFocus(true)
		},
		Message: func(msg socket.Message) {
			if hp.disposed || msg.IsBinary {
				return
			}
			hp.handleMessage(msg.Text)
		},
		Closed: func(socket.CloseEvent) {
			hp.current = nil
			hp.lastSentShot = ""
			hp.scheduleReconnect()
		},
	})
	if err != nil {
		hp.scheduleReconnect()
		return
	}
	hp.current = client
}

func (hp *hostedPresenceClient) scheduleReconnect() {
	if hp.disposed || hp.timer != nil {
		return
	}
	hp.bar.Call("setAttribute", "data-hosted-state", "reconnecting")
	var pending *time.Timer
	pending = time.AfterFunc(hp.delay, func() {
		if hp.timer == pending {
			hp.timer = nil
			hp.connect()
		}
	})
	hp.timer = pending
	hp.delay = min(2*hp.delay, 8*time.Second)
}

func (hp *hostedPresenceClient) disconnect() {
	if hp.timer != nil {
		hp.timer.Stop()
		hp.timer = nil
	}
	if client := hp.current; client != nil {
		hp.current = nil
		hp.lastSentShot = ""
		client.Dispose()
	}
}

func (hp *hostedPresenceClient) handleMessage(raw string) {
	parsed, ok := parseJSONValue(raw)
	if !ok {
		return
	}
	event := jsonString(parsed, "event")
	if event != "presence" && event != "board" {
		return
	}
	data := parsed.Get("data")
	if !data.Truthy() {
		return
	}
	hp.delay = time.Second
	hp.bar.Call("setAttribute", "data-hosted-state", "online")

	peers := parseCollaborators(data.Get("collaborators"))
	hp.renderPresence(peers, jsonInt(data, "connected"))
	hp.markPeerShotCards(peers)

	rev := jsonInt(data, "revision")
	if event == "board" && rev > hp.knownRevision {
		hp.knownRevision = rev
		hp.bar.Call("setAttribute", "data-revision", strconv.Itoa(rev))
		actor := strings.TrimSpace(jsonString(data, "actor"))
		hp.notifyBoardUpdate(actor)
	} else if rev > hp.knownRevision {
		hp.knownRevision = rev
		hp.bar.Call("setAttribute", "data-revision", strconv.Itoa(rev))
	}
}

func (hp *hostedPresenceClient) renderPresence(peers []hostedPeer, connected int) {
	if !hp.presenceEl.Truthy() {
		return
	}
	count := len(peers)
	if count == 0 && connected > 0 {
		count = connected
	}
	hp.presenceEl.Set("textContent", "")

	countSpan := hp.doc.Call("createElement", "span")
	countSpan.Set("className", "hosted-presence-count")
	countSpan.Set("textContent", fmt.Sprintf("%d online", count))
	hp.presenceEl.Call("appendChild", countSpan)

	for _, peer := range peers {
		pill := hp.doc.Call("createElement", "span")
		pill.Set("className", "peer-pill")
		if peer.Role != "" {
			pill.Call("setAttribute", "data-peer-role", peer.Role)
		}
		label := peer.Name
		if label == "" {
			label = "Collaborator"
		}
		if peer.Role != "" {
			label += " · " + peer.Role
		}
		if peer.Shot != "" {
			label += " (" + peer.Shot + ")"
		}
		pill.Set("textContent", label)
		hp.presenceEl.Call("appendChild", pill)
	}
}

func (hp *hostedPresenceClient) markPeerShotCards(peers []hostedPeer) {
	each(hp.doc, ".shot-card[data-peer-editing]", func(card js.Value) {
		card.Call("removeAttribute", "data-peer-editing")
	})
	each(hp.doc, `.shot-card [data-peer-card-pill="true"]`, func(pill js.Value) {
		pill.Call("remove")
	})

	byShot := map[string][]string{}
	for _, peer := range peers {
		shot := strings.TrimSpace(peer.Shot)
		if shot == "" {
			continue
		}
		if hp.selfName != "" && strings.EqualFold(strings.TrimSpace(peer.Name), hp.selfName) {
			continue
		}
		name := strings.TrimSpace(peer.Name)
		if name == "" {
			name = "Collaborator"
		}
		byShot[shot] = append(byShot[shot], name)
	}
	if len(byShot) == 0 {
		return
	}

	each(hp.doc, ".shot-card", func(card js.Value) {
		shotID := attr(card, "data-shot-card-id")
		if shotID == "" {
			shotID = attr(card, "data-shot-id")
		}
		names := byShot[shotID]
		if len(names) == 0 {
			return
		}
		card.Call("setAttribute", "data-peer-editing", "true")
		pill := hp.doc.Call("createElement", "span")
		pill.Set("className", "peer-pill")
		pill.Call("setAttribute", "data-peer-card-pill", "true")
		pill.Set("textContent", strings.Join(names, ", "))
		if header := query(card, ".card-top"); header.Truthy() {
			header.Call("appendChild", pill)
		} else {
			card.Call("appendChild", pill)
		}
	})
}

func (hp *hostedPresenceClient) notifyBoardUpdate(actor string) {
	msg := "Board updated"
	if actor != "" {
		msg = fmt.Sprintf("Board updated by %s", actor)
	}
	emitStudioToast(hp.doc, msg+" — Reload to see latest", "info")

	banner := query(hp.bar, "#hosted-board-update")
	if !banner.Truthy() {
		banner = hp.doc.Call("createElement", "span")
		banner.Set("id", "hosted-board-update")
		banner.Set("className", "hosted-update-banner")
		banner.Call("setAttribute", "role", "status")

		textSpan := hp.doc.Call("createElement", "span")
		textSpan.Call("setAttribute", "data-hosted-update-text", "true")
		banner.Call("appendChild", textSpan)

		reloadLink := hp.doc.Call("createElement", "a")
		reloadLink.Set("className", "button secondary")
		loc := js.Global().Get("location")
		href := loc.Get("pathname").String() + loc.Get("search").String()
		if href == "" {
			href = "/"
		}
		reloadLink.Call("setAttribute", "href", href)
		reloadLink.Call("setAttribute", "data-reload", "true")
		reloadLink.Set("textContent", "Reload")
		banner.Call("appendChild", reloadLink)

		hp.bar.Call("appendChild", banner)
	}
	if textSpan := query(banner, "[data-hosted-update-text]"); textSpan.Truthy() {
		textSpan.Set("textContent", msg+" — ")
	}
	banner.Set("hidden", false)
}

func parseCollaborators(arr js.Value) []hostedPeer {
	if !arr.Truthy() || !js.Global().Get("Array").Call("isArray", arr).Bool() {
		return nil
	}
	n := arr.Length()
	peers := make([]hostedPeer, 0, n)
	for i := 0; i < n; i++ {
		item := arr.Index(i)
		if !item.Truthy() {
			continue
		}
		peers = append(peers, hostedPeer{
			ID:   jsonString(item, "id"),
			Name: jsonString(item, "name"),
			Role: jsonString(item, "role"),
			Shot: jsonString(item, "shot"),
		})
	}
	return peers
}

func jsonString(obj js.Value, key string) string {
	if !obj.Truthy() {
		return ""
	}
	v := obj.Get(key)
	if v.Type() != js.TypeString {
		return ""
	}
	return v.String()
}

func jsonInt(obj js.Value, key string) int {
	if !obj.Truthy() {
		return 0
	}
	v := obj.Get(key)
	if v.Type() != js.TypeNumber {
		return 0
	}
	return v.Int()
}

func stringifyJSONValue(v any) (out string) {
	defer func() {
		if recover() != nil {
			out = ""
		}
	}()
	s := js.Global().Get("JSON").Call("stringify", v)
	if s.Type() != js.TypeString {
		return ""
	}
	return s.String()
}
