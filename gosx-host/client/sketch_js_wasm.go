//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"syscall/js"

	"m31labs.dev/gosx/client/browser"
)

type sketchPoint struct {
	X, Y float64
}

type sketchStroke struct {
	Tool   string
	Color  string
	Width  float64
	Points []sketchPoint
}

type sketchClient struct {
	*eventScope
	root        js.Value
	form        js.Value
	canvas      js.Value
	drawCtx     js.Value
	inkCanvas   js.Value
	inkCtx      js.Value
	status      js.Value
	saveBtn     js.Value
	undoBtn     js.Value
	redoBtn     js.Value
	width       int
	height      int
	tool        string
	color       string
	strokeWidth float64
	showGuides  bool
	bakeUnder   bool
	opacity     float64
	drawing     bool
	saving      bool
	active      *sketchStroke
	strokes     []sketchStroke
	redoStack   []sketchStroke
	underlayImg js.Value
	underlayOK  bool
	underlayURL string
	imgFuncs    []js.Func
}

func mountSketch(parent context.Context, root js.Value) *sketchClient {
	canvas := query(root, "[data-sketch-canvas]")
	if !canvas.Truthy() {
		return nil
	}
	w, _ := strconv.Atoi(attr(root, "data-canvas-width"))
	h, _ := strconv.Atoi(attr(root, "data-canvas-height"))
	if w <= 0 {
		w = canvas.Get("width").Int()
	}
	if h <= 0 {
		h = canvas.Get("height").Int()
	}
	if w <= 0 || h <= 0 {
		w, h = 960, 540
	}
	canvas.Set("width", w)
	canvas.Set("height", h)

	doc := js.Global().Get("document")
	inkCanvas := doc.Call("createElement", "canvas")
	inkCanvas.Set("width", w)
	inkCanvas.Set("height", h)

	sc := &sketchClient{
		eventScope:  newEventScope(parent),
		root:        root,
		form:        query(root, "[data-sketch-form]"),
		canvas:      canvas,
		drawCtx:     canvas.Call("getContext", "2d"),
		inkCanvas:   inkCanvas,
		inkCtx:      inkCanvas.Call("getContext", "2d"),
		status:      query(root, "[data-sketch-status]"),
		saveBtn:     query(root, "[data-sketch-save]"),
		undoBtn:     query(root, "[data-sketch-undo]"),
		redoBtn:     query(root, "[data-sketch-redo]"),
		width:       w,
		height:      h,
		tool:        "brush",
		color:       "#27342d",
		strokeWidth: 5,
		showGuides:  true,
		bakeUnder:   true,
		opacity:     0.35,
	}

	if widthInput := query(root, "[data-sketch-width]"); widthInput.Truthy() {
		if v, err := strconv.ParseFloat(widthInput.Get("value").String(), 64); err == nil && v >= 1 {
			sc.strokeWidth = v
		}
		sc.on(widthInput, "input", func(js.Value) {
			if v, err := strconv.ParseFloat(widthInput.Get("value").String(), 64); err == nil && v >= 1 {
				sc.strokeWidth = v
				setText(query(root, "[data-sketch-width-label]"), fmt.Sprintf("%.0f px", v))
			}
		})
	}

	if guidesInput := query(root, "[data-sketch-guides]"); guidesInput.Truthy() {
		sc.showGuides = guidesInput.Get("checked").Bool()
		sc.on(guidesInput, "change", func(js.Value) {
			sc.showGuides = guidesInput.Get("checked").Bool()
			sc.render()
		})
	}

	if bakeInput := query(root, "[data-sketch-bake-underlay]"); bakeInput.Truthy() {
		sc.bakeUnder = bakeInput.Get("checked").Bool()
		sc.on(bakeInput, "change", func(js.Value) {
			sc.bakeUnder = bakeInput.Get("checked").Bool()
		})
	}

	if opacityInput := query(root, "[data-sketch-opacity]"); opacityInput.Truthy() {
		if v, err := strconv.ParseFloat(opacityInput.Get("value").String(), 64); err == nil {
			sc.opacity = math.Max(0, math.Min(1, v/100.0))
		}
		sc.on(opacityInput, "input", func(js.Value) {
			if v, err := strconv.ParseFloat(opacityInput.Get("value").String(), 64); err == nil {
				sc.opacity = math.Max(0, math.Min(1, v/100.0))
				setText(query(root, "[data-sketch-opacity-label]"), fmt.Sprintf("%.0f%%", v))
				sc.render()
			}
		})
	}

	if underlaySelect := query(root, "[data-sketch-underlay]"); underlaySelect.Truthy() {
		sc.loadUnderlay(underlaySelect.Get("value").String())
		sc.on(underlaySelect, "change", func(js.Value) {
			sc.loadUnderlay(underlaySelect.Get("value").String())
		})
	}

	sc.on(root, "click", func(e js.Value) {
		target := e.Get("target")
		if btn := closest(target, "[data-sketch-tool]"); btn.Truthy() {
			sc.setTool(attr(btn, "data-sketch-tool"))
			return
		}
		if btn := closest(target, "[data-sketch-color]"); btn.Truthy() {
			sc.setColor(attr(btn, "data-sketch-color"))
			return
		}
		if closest(target, "[data-sketch-undo]").Truthy() {
			sc.undo()
			return
		}
		if closest(target, "[data-sketch-redo]").Truthy() {
			sc.redo()
			return
		}
		if closest(target, "[data-sketch-clear]").Truthy() {
			sc.clearCanvas()
			return
		}
		if closest(target, "[data-sketch-save]").Truthy() {
			sc.save()
			return
		}
	})

	sc.on(root, "keydown", func(e js.Value) {
		if !(e.Get("ctrlKey").Bool() || e.Get("metaKey").Bool()) {
			return
		}
		key := strings.ToLower(e.Get("key").String())
		if key == "z" {
			e.Call("preventDefault")
			if e.Get("shiftKey").Bool() {
				sc.redo()
			} else {
				sc.undo()
			}
		} else if key == "y" {
			e.Call("preventDefault")
			sc.redo()
		}
	})

	sc.on(canvas, "pointerdown", func(e js.Value) {
		if e.Get("button").Int() != 0 {
			return
		}
		e.Call("preventDefault")
		pt, ok := sc.canvasPoint(e)
		if !ok {
			return
		}
		canvas.Call("setPointerCapture", e.Get("pointerId"))
		sc.drawing = true
		strokeColor := sc.color
		if sc.tool == "camera_arrow" && strokeColor == "#27342d" {
			strokeColor = "#2667a8"
		} else if sc.tool == "action_arrow" && strokeColor == "#27342d" {
			strokeColor = "#b84a32"
		}
		sc.active = &sketchStroke{
			Tool:   sc.tool,
			Color:  strokeColor,
			Width:  sc.strokeWidth,
			Points: []sketchPoint{pt, pt},
		}
		sc.render()
	})

	sc.on(canvas, "pointermove", func(e js.Value) {
		if !sc.drawing || sc.active == nil {
			return
		}
		e.Call("preventDefault")
		pt, ok := sc.canvasPoint(e)
		if !ok {
			return
		}
		switch sc.active.Tool {
		case "line", "camera_arrow", "action_arrow":
			sc.active.Points[1] = pt
		default:
			last := sc.active.Points[len(sc.active.Points)-1]
			if math.Hypot(pt.X-last.X, pt.Y-last.Y) >= 1.5 {
				sc.active.Points = append(sc.active.Points, pt)
			}
		}
		sc.render()
	})

	finishStroke := func(js.Value) {
		if !sc.drawing || sc.active == nil {
			return
		}
		sc.drawing = false
		sc.strokes = append(sc.strokes, *sc.active)
		sc.active = nil
		sc.redoStack = nil
		sc.syncHistoryButtons()
		sc.render()
		setText(sc.status, fmt.Sprintf("%d stroke(s) on canvas · unsaved", len(sc.strokes)))
	}
	for _, ev := range []string{"pointerup", "pointercancel", "lostpointercapture"} {
		sc.on(canvas, ev, finishStroke)
	}

	sc.syncHistoryButtons()
	sc.render()
	root.Call("setAttribute", "data-sketch-ready", "true")
	return sc
}

func (sc *sketchClient) canvasPoint(e js.Value) (sketchPoint, bool) {
	box := sc.canvas.Call("getBoundingClientRect")
	bw := box.Get("width").Float()
	bh := box.Get("height").Float()
	if !finite(bw) || !finite(bh) || bw <= 0 || bh <= 0 {
		return sketchPoint{}, false
	}
	x := (e.Get("clientX").Float() - box.Get("left").Float()) * float64(sc.width) / bw
	y := (e.Get("clientY").Float() - box.Get("top").Float()) * float64(sc.height) / bh
	if !finite(x) || !finite(y) {
		return sketchPoint{}, false
	}
	return sketchPoint{X: x, Y: y}, true
}

func (sc *sketchClient) setTool(tool string) {
	if tool == "" {
		return
	}
	sc.tool = tool
	each(sc.root, "[data-sketch-tool]", func(btn js.Value) {
		active := attr(btn, "data-sketch-tool") == tool
		btn.Call("setAttribute", "aria-pressed", strconv.FormatBool(active))
		if active {
			btn.Set("className", "button primary")
		} else {
			btn.Set("className", "button secondary")
		}
	})
	switch tool {
	case "camera_arrow":
		sc.setColor("#2667a8")
	case "action_arrow":
		sc.setColor("#b84a32")
	}
}

func (sc *sketchClient) setColor(hex string) {
	if hex == "" {
		return
	}
	sc.color = hex
	each(sc.root, "[data-sketch-color]", func(btn js.Value) {
		active := strings.EqualFold(attr(btn, "data-sketch-color"), hex)
		btn.Call("setAttribute", "aria-pressed", strconv.FormatBool(active))
		if active {
			btn.Set("className", "button primary")
		} else {
			btn.Set("className", "button secondary")
		}
	})
}

func (sc *sketchClient) loadUnderlay(src string) {
	sc.underlayURL = src
	sc.underlayOK = false
	sc.underlayImg = js.Undefined()
	if src == "" {
		sc.render()
		return
	}
	img := js.Global().Get("Image").New()
	var onLoad, onErr js.Func
	onLoad = js.FuncOf(func(js.Value, []js.Value) any {
		if sc.disposed || sc.underlayURL != src {
			return nil
		}
		sc.underlayImg = img
		sc.underlayOK = true
		sc.render()
		return nil
	})
	onErr = js.FuncOf(func(js.Value, []js.Value) any {
		if sc.disposed || sc.underlayURL != src {
			return nil
		}
		sc.underlayOK = false
		setText(sc.status, "Underlay reference could not be loaded.")
		sc.render()
		return nil
	})
	sc.imgFuncs = append(sc.imgFuncs, onLoad, onErr)
	img.Set("onload", onLoad)
	img.Set("onerror", onErr)
	img.Set("src", src)
}

func (sc *sketchClient) undo() {
	if len(sc.strokes) == 0 {
		return
	}
	last := sc.strokes[len(sc.strokes)-1]
	sc.strokes = sc.strokes[:len(sc.strokes)-1]
	sc.redoStack = append(sc.redoStack, last)
	sc.syncHistoryButtons()
	sc.render()
	setText(sc.status, fmt.Sprintf("Undid stroke · %d stroke(s) remaining", len(sc.strokes)))
}

func (sc *sketchClient) redo() {
	if len(sc.redoStack) == 0 {
		return
	}
	last := sc.redoStack[len(sc.redoStack)-1]
	sc.redoStack = sc.redoStack[:len(sc.redoStack)-1]
	sc.strokes = append(sc.strokes, last)
	sc.syncHistoryButtons()
	sc.render()
	setText(sc.status, fmt.Sprintf("Redid stroke · %d stroke(s) on canvas", len(sc.strokes)))
}

func (sc *sketchClient) clearCanvas() {
	if len(sc.strokes) == 0 && len(sc.redoStack) == 0 {
		return
	}
	sc.strokes = nil
	sc.redoStack = nil
	sc.active = nil
	sc.syncHistoryButtons()
	sc.render()
	setText(sc.status, "Canvas cleared.")
}

func (sc *sketchClient) syncHistoryButtons() {
	if sc.undoBtn.Truthy() {
		sc.undoBtn.Set("disabled", len(sc.strokes) == 0)
	}
	if sc.redoBtn.Truthy() {
		sc.redoBtn.Set("disabled", len(sc.redoStack) == 0)
	}
}

func (sc *sketchClient) renderInkLayer() {
	ctx := sc.inkCtx
	ctx.Call("clearRect", 0, 0, sc.width, sc.height)
	for i := range sc.strokes {
		drawSketchStroke(ctx, sc.strokes[i])
	}
	if sc.active != nil {
		drawSketchStroke(ctx, *sc.active)
	}
}

func (sc *sketchClient) drawUnderlay(ctx js.Value) {
	if !sc.underlayOK || !sc.underlayImg.Truthy() || sc.opacity <= 0 {
		return
	}
	iw := sc.underlayImg.Get("naturalWidth").Float()
	ih := sc.underlayImg.Get("naturalHeight").Float()
	if iw <= 0 || ih <= 0 {
		return
	}
	cw, ch := float64(sc.width), float64(sc.height)
	scale := math.Min(cw/iw, ch/ih)
	dw, dh := iw*scale, ih*scale
	dx, dy := (cw-dw)/2, (ch-dh)/2
	ctx.Call("save")
	ctx.Set("globalAlpha", sc.opacity)
	ctx.Call("drawImage", sc.underlayImg, dx, dy, dw, dh)
	ctx.Call("restore")
}

func (sc *sketchClient) drawGuides(ctx js.Value) {
	if !sc.showGuides {
		return
	}
	cw, ch := float64(sc.width), float64(sc.height)
	ctx.Call("save")
	ctx.Set("strokeStyle", "rgba(88, 115, 74, 0.42)")
	ctx.Set("lineWidth", 1)
	ctx.Call("setLineDash", []any{})
	for i := 1; i <= 2; i++ {
		x := cw * float64(i) / 3.0
		ctx.Call("beginPath")
		ctx.Call("moveTo", x, 0)
		ctx.Call("lineTo", x, ch)
		ctx.Call("stroke")

		y := ch * float64(i) / 3.0
		ctx.Call("beginPath")
		ctx.Call("moveTo", 0, y)
		ctx.Call("lineTo", cw, y)
		ctx.Call("stroke")
	}

	// Action safe (90%) and Title safe (80%) frames.
	ctx.Set("strokeStyle", "rgba(39, 52, 45, 0.30)")
	ctx.Call("setLineDash", []any{6, 5})
	ctx.Call("strokeRect", cw*0.05, ch*0.05, cw*0.90, ch*0.90)
	ctx.Call("strokeRect", cw*0.10, ch*0.10, cw*0.80, ch*0.80)

	// Center registration cross.
	ctx.Call("setLineDash", []any{})
	cx, cy := cw/2, ch/2
	ctx.Call("beginPath")
	ctx.Call("moveTo", cx-10, cy)
	ctx.Call("lineTo", cx+10, cy)
	ctx.Call("moveTo", cx, cy-10)
	ctx.Call("lineTo", cx, cy+10)
	ctx.Call("stroke")
	ctx.Call("restore")
}

func (sc *sketchClient) render() {
	if !sc.drawCtx.Truthy() {
		return
	}
	sc.renderInkLayer()

	ctx := sc.drawCtx
	ctx.Call("save")
	ctx.Set("fillStyle", "#fffef9")
	ctx.Call("fillRect", 0, 0, sc.width, sc.height)
	sc.drawUnderlay(ctx)
	sc.drawGuides(ctx)
	ctx.Call("drawImage", sc.inkCanvas, 0, 0)

	// Crisp border frame.
	ctx.Set("strokeStyle", "#c9cec0")
	ctx.Set("lineWidth", 2)
	ctx.Call("strokeRect", 1, 1, sc.width-2, sc.height-2)
	ctx.Call("restore")
}

func drawSketchStroke(ctx js.Value, s sketchStroke) {
	if len(s.Points) == 0 {
		return
	}
	ctx.Call("save")
	ctx.Set("lineCap", "round")
	ctx.Set("lineJoin", "round")

	switch s.Tool {
	case "eraser":
		ctx.Set("globalCompositeOperation", "destination-out")
		ctx.Set("strokeStyle", "rgba(0,0,0,1)")
		ctx.Set("lineWidth", math.Max(4, s.Width*2.2))
		traceFreehand(ctx, s.Points)
	case "line":
		ctx.Set("strokeStyle", s.Color)
		ctx.Set("lineWidth", s.Width)
		a, b := s.Points[0], s.Points[len(s.Points)-1]
		ctx.Call("beginPath")
		ctx.Call("moveTo", a.X, a.Y)
		ctx.Call("lineTo", b.X, b.Y)
		ctx.Call("stroke")
	case "camera_arrow":
		drawDirectionalArrow(ctx, s.Points[0], s.Points[len(s.Points)-1], s.Color, s.Width, "CAM")
	case "action_arrow":
		drawDirectionalArrow(ctx, s.Points[0], s.Points[len(s.Points)-1], s.Color, s.Width, "")
	default:
		ctx.Set("strokeStyle", s.Color)
		ctx.Set("lineWidth", s.Width)
		traceFreehand(ctx, s.Points)
	}
	ctx.Call("restore")
}

func traceFreehand(ctx js.Value, pts []sketchPoint) {
	ctx.Call("beginPath")
	if len(pts) == 1 {
		ctx.Call("moveTo", pts[0].X, pts[0].Y)
		ctx.Call("lineTo", pts[0].X+0.1, pts[0].Y+0.1)
		ctx.Call("stroke")
		return
	}
	ctx.Call("moveTo", pts[0].X, pts[0].Y)
	for i := 1; i < len(pts)-1; i++ {
		midX := (pts[i].X + pts[i+1].X) / 2
		midY := (pts[i].Y + pts[i+1].Y) / 2
		ctx.Call("quadraticCurveTo", pts[i].X, pts[i].Y, midX, midY)
	}
	last := pts[len(pts)-1]
	ctx.Call("lineTo", last.X, last.Y)
	ctx.Call("stroke")
}

func drawDirectionalArrow(ctx js.Value, a, b sketchPoint, color string, width float64, badge string) {
	dx, dy := b.X-a.X, b.Y-a.Y
	dist := math.Hypot(dx, dy)
	if dist < 2 {
		return
	}
	angle := math.Atan2(dy, dx)
	headLen := math.Max(14, width*3.2)
	if headLen > dist*0.55 {
		headLen = dist * 0.55
	}
	shaftEndX := b.X - math.Cos(angle)*(headLen*0.75)
	shaftEndY := b.Y - math.Sin(angle)*(headLen*0.75)

	ctx.Set("strokeStyle", color)
	ctx.Set("fillStyle", color)
	ctx.Set("lineWidth", math.Max(3, width))
	ctx.Call("beginPath")
	ctx.Call("moveTo", a.X, a.Y)
	ctx.Call("lineTo", shaftEndX, shaftEndY)
	ctx.Call("stroke")

	// Filled arrowhead triangle.
	wing := 0.45
	ctx.Call("beginPath")
	ctx.Call("moveTo", b.X, b.Y)
	ctx.Call("lineTo", b.X-headLen*math.Cos(angle-wing), b.Y-headLen*math.Sin(angle-wing))
	ctx.Call("lineTo", b.X-headLen*math.Cos(angle+wing), b.Y-headLen*math.Sin(angle+wing))
	ctx.Call("closePath")
	ctx.Call("fill")

	if badge != "" && dist >= 42 {
		ctx.Set("font", "700 12px Inter, system-ui, sans-serif")
		ctx.Call("fillText", badge, a.X+6, a.Y-8)
	}
}

func (sc *sketchClient) save() {
	if sc.saving || !sc.form.Truthy() {
		return
	}
	sc.saving = true
	if sc.saveBtn.Truthy() {
		sc.saveBtn.Set("disabled", true)
	}
	setText(sc.status, "Saving sketch take…")

	// Render a clean export PNG without guide lines.
	doc := js.Global().Get("document")
	exportCanvas := doc.Call("createElement", "canvas")
	exportCanvas.Set("width", sc.width)
	exportCanvas.Set("height", sc.height)
	ectx := exportCanvas.Call("getContext", "2d")
	ectx.Set("fillStyle", "#fffef9")
	ectx.Call("fillRect", 0, 0, sc.width, sc.height)
	if sc.bakeUnder {
		sc.drawUnderlay(ectx)
	}
	sc.renderInkLayer()
	ectx.Call("drawImage", sc.inkCanvas, 0, 0)
	dataURL := exportCanvas.Call("toDataURL", "image/png").String()

	values := formValues(sc.form)
	values.Set("image", dataURL)
	if sel := query(sc.form, "[data-sketch-select]"); sel.Truthy() && sel.Get("checked").Bool() {
		values.Set("select_sketch", "true")
	} else {
		values.Del("select_sketch")
	}
	body := []byte(values.Encode())

	go func() {
		resp, err := browser.Fetch(sc.ctx, browser.FetchRequest{
			URL:         "/sketch/save",
			Method:      "POST",
			ContentType: "application/x-www-form-urlencoded",
			Headers:     map[string]string{"Accept": "application/json"},
			Body:        body,
		})
		if sc.disposed {
			return
		}
		sc.saving = false
		if sc.saveBtn.Truthy() {
			sc.saveBtn.Set("disabled", false)
		}
		if err != nil {
			setText(sc.status, "Could not reach the local workspace to save the sketch.")
			return
		}
		if resp.Status != 200 {
			msg := strings.TrimSpace(string(resp.Body))
			if parsed, ok := parseJSJSON(msg); ok {
				if errVal := parsed.Get("error"); errVal.Type() == js.TypeString && errVal.String() != "" {
					msg = errVal.String()
				}
			}
			if msg == "" {
				msg = fmt.Sprintf("Save failed (HTTP %d)", resp.Status)
			}
			setText(sc.status, msg)
			return
		}
		parsed, ok := parseJSJSON(string(resp.Body))
		if !ok {
			setText(sc.status, "Sketch saved, but response could not be parsed. Reload to view.")
			return
		}
		rev := parsed.Get("revision").Int()
		take := parsed.Get("take").Int()
		selected := parsed.Get("selected").Bool()
		imgURL := parsed.Get("url").String()
		revStr := strconv.Itoa(rev)
		each(js.Global().Get("document"), `input[name="revision"]`, func(inp js.Value) {
			inp.Set("value", revStr)
		})
		sc.prependTakeCard(take, selected, imgURL)
		label := fmt.Sprintf("Saved as Sketch take %d", take)
		if selected {
			label += " · selected as active composition sketch"
		}
		setText(sc.status, label)
	}()
}

func (sc *sketchClient) prependTakeCard(take int, selected bool, imgURL string) {
	grid := query(sc.root, "[data-sketch-takes]")
	if !grid.Truthy() {
		return
	}
	if empty := query(grid, "[data-sketch-empty]"); empty.Truthy() {
		empty.Call("remove")
	}
	doc := js.Global().Get("document")
	card := doc.Call("createElement", "article")
	card.Set("className", "paper take-card")
	title := doc.Call("createElement", "h3")
	heading := fmt.Sprintf("Sketch · take %d", take)
	if selected {
		heading += " · selected"
	}
	title.Set("textContent", heading)
	img := doc.Call("createElement", "img")
	img.Set("src", imgURL)
	img.Set("alt", heading)
	caption := doc.Call("createElement", "p")
	caption.Set("className", "fine")
	caption.Set("textContent", "canvas-sketch.png")
	card.Call("appendChild", title)
	card.Call("appendChild", img)
	card.Call("appendChild", caption)
	grid.Call("prepend", card)
}

func (sc *sketchClient) Dispose() {
	if sc == nil || sc.disposed {
		return
	}
	for _, fn := range sc.imgFuncs {
		fn.Release()
	}
	sc.imgFuncs = nil
	sc.eventScope.Dispose()
}

// parseJSJSON parses JSON using the browser's native JSON.parse so the
// Go-WASM bundle avoids pulling in Go's reflection-heavy encoding/json package.
func parseJSJSON(raw string) (val js.Value, ok bool) {
	if raw == "" {
		return js.Undefined(), false
	}
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	val = js.Global().Get("JSON").Call("parse", raw)
	return val, val.Truthy()
}

func jsString(v js.Value, key string) string {
	if !v.Truthy() {
		return ""
	}
	f := v.Get(key)
	if f.Type() != js.TypeString {
		return ""
	}
	return f.String()
}

func jsFloat(v js.Value, key string) float64 {
	if !v.Truthy() {
		return 0
	}
	f := v.Get(key)
	if f.Type() != js.TypeNumber {
		return 0
	}
	n := f.Float()
	if !finite(n) {
		return 0
	}
	return n
}

// --- Interactive CanvasBoard controller for view=canvas ---

type wireCanvasBoardNode struct {
	ID     string
	Kind   string
	X      float64
	Y      float64
	Width  float64
	Height float64
	X1     float64
	Y1     float64
	X2     float64
	Y2     float64
	Color  string
	Text   string
	Src    string
}

type wireCanvasBoardPayload struct {
	PanX       float64
	PanY       float64
	Zoom       float64
	Background string
	Nodes      []wireCanvasBoardNode
}

func decodeWireCanvasBoard(raw string) wireCanvasBoardPayload {
	var p wireCanvasBoardPayload
	root, ok := parseJSJSON(raw)
	if !ok {
		return p
	}
	if board := root.Get("board"); board.Truthy() {
		if pan := board.Get("pan"); pan.Truthy() {
			p.PanX = jsFloat(pan, "x")
			p.PanY = jsFloat(pan, "y")
		}
		p.Zoom = jsFloat(board, "zoom")
	}
	p.Background = jsString(root, "background")
	if nodes := root.Get("nodes"); nodes.Truthy() && nodes.Length() > 0 {
		p.Nodes = make([]wireCanvasBoardNode, 0, nodes.Length())
		for i := 0; i < nodes.Length(); i++ {
			item := nodes.Index(i)
			p.Nodes = append(p.Nodes, wireCanvasBoardNode{
				ID:     jsString(item, "id"),
				Kind:   jsString(item, "kind"),
				X:      jsFloat(item, "x"),
				Y:      jsFloat(item, "y"),
				Width:  jsFloat(item, "width"),
				Height: jsFloat(item, "height"),
				X1:     jsFloat(item, "x1"),
				Y1:     jsFloat(item, "y1"),
				X2:     jsFloat(item, "x2"),
				Y2:     jsFloat(item, "y2"),
				Color:  jsString(item, "color"),
				Text:   jsString(item, "text"),
				Src:    jsString(item, "src"),
			})
		}
	}
	return p
}

type canvasBoardClient struct {
	*eventScope
	root        js.Value
	canvas      js.Value
	drawCtx     js.Value
	status      js.Value
	payload     wireCanvasBoardPayload
	panX, panY  float64
	zoom        float64
	initPanX    float64
	initPanY    float64
	initZoom    float64
	dragging    bool
	moved       bool
	lastX       float64
	lastY       float64
	selectedID  string
	projectID   string
	images      map[string]js.Value
	imgReady    map[string]bool
	imgFuncs    []js.Func
}

func mountCanvasBoard(parent context.Context, root js.Value) *canvasBoardClient {
	canvas := query(root, `canvas[data-gosx-engine-component="CanvasBoard"]`)
	if !canvas.Truthy() {
		return nil
	}
	payload := decodeWireCanvasBoard(attr(canvas, "data-gosx-engine-props"))
	zoom := payload.Zoom
	if zoom <= 0 {
		zoom = 1.0
	}
	bc := &canvasBoardClient{
		eventScope: newEventScope(parent),
		root:       root,
		canvas:     canvas,
		drawCtx:    canvas.Call("getContext", "2d"),
		status:     query(root, "[data-board-status]"),
		payload:    payload,
		panX:       payload.PanX,
		panY:       payload.PanY,
		zoom:       zoom,
		initPanX:   payload.PanX,
		initPanY:   payload.PanY,
		initZoom:   zoom,
		projectID:  attr(root, "data-project-id"),
		images:     map[string]js.Value{},
		imgReady:   map[string]bool{},
	}

	bc.preloadImages()

	bc.on(root, "click", func(e js.Value) {
		target := e.Get("target")
		if closest(target, "[data-board-zoom-in]").Truthy() {
			bc.setZoom(bc.zoom * 1.2)
		} else if closest(target, "[data-board-zoom-out]").Truthy() {
			bc.setZoom(bc.zoom / 1.2)
		} else if closest(target, "[data-board-reset]").Truthy() {
			bc.panX, bc.panY, bc.zoom = bc.initPanX, bc.initPanY, bc.initZoom
			bc.render()
			bc.announceView()
		} else if closest(target, "[data-board-fit]").Truthy() {
			bc.fitAll()
		}
	})

	bc.on(canvas, "wheel", func(e js.Value) {
		e.Call("preventDefault")
		delta := e.Get("deltaY").Float()
		factor := 0.9
		if delta < 0 {
			factor = 1.11
		}
		bc.setZoom(bc.zoom * factor)
	})

	bc.on(canvas, "pointerdown", func(e js.Value) {
		if e.Get("button").Int() != 0 {
			return
		}
		e.Call("preventDefault")
		canvas.Call("setPointerCapture", e.Get("pointerId"))
		bc.dragging = true
		bc.moved = false
		bc.lastX = e.Get("clientX").Float()
		bc.lastY = e.Get("clientY").Float()
	})

	bc.on(canvas, "pointermove", func(e js.Value) {
		if !bc.dragging {
			return
		}
		cx := e.Get("clientX").Float()
		cy := e.Get("clientY").Float()
		dx := cx - bc.lastX
		dy := cy - bc.lastY
		if math.Hypot(dx, dy) > 3 {
			bc.moved = true
		}
		bc.lastX, bc.lastY = cx, cy
		box := canvas.Call("getBoundingClientRect")
		bw, bh := box.Get("width").Float(), box.Get("height").Float()
		if bw > 0 && bh > 0 {
			scaleX := float64(canvas.Get("width").Int()) / bw
			scaleY := float64(canvas.Get("height").Int()) / bh
			bc.panX -= (dx * scaleX) / bc.zoom
			bc.panY += (dy * scaleY) / bc.zoom
			bc.render()
		}
	})

	bc.on(canvas, "pointerup", func(e js.Value) {
		if !bc.dragging {
			return
		}
		bc.dragging = false
		if !bc.moved {
			bc.pickAt(e)
		}
	})
	for _, ev := range []string{"pointercancel", "lostpointercapture"} {
		bc.on(canvas, ev, func(js.Value) { bc.dragging = false })
	}

	bc.on(canvas, "dblclick", func(e js.Value) {
		if shotID := bc.hitShot(e); shotID != "" && bc.projectID != "" {
			q := url.Values{"project": {bc.projectID}, "view": {"sketch"}, "shot": {shotID}}
			js.Global().Get("location").Set("href", "/?"+q.Encode())
		}
	})

	bc.render()
	root.Call("setAttribute", "data-beat-board-ready", "true")
	return bc
}

func (bc *canvasBoardClient) preloadImages() {
	for _, node := range bc.payload.Nodes {
		if node.Kind != "image" || node.Src == "" {
			continue
		}
		if _, seen := bc.images[node.Src]; seen {
			continue
		}
		src := node.Src
		img := js.Global().Get("Image").New()
		bc.images[src] = img
		onLoad := js.FuncOf(func(js.Value, []js.Value) any {
			if bc.disposed {
				return nil
			}
			bc.imgReady[src] = true
			bc.render()
			return nil
		})
		bc.imgFuncs = append(bc.imgFuncs, onLoad)
		img.Set("onload", onLoad)
		img.Set("src", src)
	}
}

func (bc *canvasBoardClient) setZoom(next float64) {
	bc.zoom = math.Max(0.25, math.Min(2.5, next))
	bc.render()
	bc.announceView()
}

func (bc *canvasBoardClient) announceView() {
	setText(bc.status, fmt.Sprintf("Zoom %.0f%% · Drag to pan, scroll to zoom, click a shot card to inspect or double-click to sketch.", bc.zoom*100))
}

func (bc *canvasBoardClient) fitAll() {
	if len(bc.payload.Nodes) == 0 {
		return
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, n := range bc.payload.Nodes {
		switch n.Kind {
		case "rect", "image":
			minX = math.Min(minX, n.X)
			maxX = math.Max(maxX, n.X+n.Width)
			minY = math.Min(minY, n.Y)
			maxY = math.Max(maxY, n.Y+n.Height)
		}
	}
	if math.IsInf(minX, 1) {
		return
	}
	cw := float64(bc.canvas.Get("width").Int())
	ch := float64(bc.canvas.Get("height").Int())
	bw := math.Max(1, maxX-minX+60)
	bh := math.Max(1, maxY-minY+60)
	bc.panX = (minX + maxX) / 2
	bc.panY = (minY + maxY) / 2
	bc.zoom = math.Max(0.25, math.Min(1.2, math.Min(cw/bw, ch/bh)))
	bc.render()
	bc.announceView()
}

func (bc *canvasBoardClient) screenToWorld(e js.Value) (float64, float64, bool) {
	box := bc.canvas.Call("getBoundingClientRect")
	bw, bh := box.Get("width").Float(), box.Get("height").Float()
	if bw <= 0 || bh <= 0 {
		return 0, 0, false
	}
	cw := float64(bc.canvas.Get("width").Int())
	ch := float64(bc.canvas.Get("height").Int())
	sx := (e.Get("clientX").Float() - box.Get("left").Float()) * cw / bw
	sy := (e.Get("clientY").Float() - box.Get("top").Float()) * ch / bh
	wx := (sx-cw/2)/bc.zoom + bc.panX
	wy := (ch/2-sy)/bc.zoom + bc.panY
	return wx, wy, true
}

func (bc *canvasBoardClient) hitShot(e js.Value) string {
	wx, wy, ok := bc.screenToWorld(e)
	if !ok {
		return ""
	}
	for i := len(bc.payload.Nodes) - 1; i >= 0; i-- {
		n := bc.payload.Nodes[i]
		if n.Kind == "rect" && strings.HasPrefix(n.ID, "shot:") {
			if wx >= n.X && wx <= n.X+n.Width && wy >= n.Y && wy <= n.Y+n.Height {
				return strings.TrimPrefix(n.ID, "shot:")
			}
		}
	}
	return ""
}

func (bc *canvasBoardClient) pickAt(e js.Value) {
	shotID := bc.hitShot(e)
	bc.selectedID = shotID
	bc.render()
	if shotID != "" {
		setText(bc.status, fmt.Sprintf("Selected shot %s · double-click to open in Sketch pad, or use the accessible index below.", shotID))
	} else {
		bc.announceView()
	}
}

func (bc *canvasBoardClient) render() {
	if !bc.drawCtx.Truthy() {
		return
	}
	ctx := bc.drawCtx
	cw := float64(bc.canvas.Get("width").Int())
	ch := float64(bc.canvas.Get("height").Int())
	halfW, halfH := cw/2, ch/2
	toSX := func(wx float64) float64 { return (wx-bc.panX)*bc.zoom + halfW }
	toSY := func(wy float64) float64 { return halfH - (wy-bc.panY)*bc.zoom }

	bg := bc.payload.Background
	if bg == "" {
		bg = "#f4f3ed"
	}
	ctx.Call("save")
	ctx.Set("fillStyle", bg)
	ctx.Call("fillRect", 0, 0, cw, ch)

	// Subtle dot grid in world space.
	step := 40.0 * bc.zoom
	if step >= 16 {
		ctx.Set("fillStyle", "rgba(101, 114, 102, 0.22)")
		offX := math.Mod(halfW-bc.panX*bc.zoom, step)
		offY := math.Mod(halfH+bc.panY*bc.zoom, step)
		for gx := offX; gx < cw; gx += step {
			for gy := offY; gy < ch; gy += step {
				ctx.Call("fillRect", gx, gy, 1.5, 1.5)
			}
		}
	}

	for _, n := range bc.payload.Nodes {
		switch n.Kind {
		case "rect":
			sx := toSX(n.X)
			sy := toSY(n.Y + n.Height)
			sw := n.Width * bc.zoom
			sh := n.Height * bc.zoom
			if sx+sw < -40 || sx > cw+40 || sy+sh < -40 || sy > ch+40 {
				continue
			}
			color := n.Color
			if color == "" {
				color = "#fffef9"
			}
			ctx.Set("fillStyle", color)
			ctx.Call("fillRect", sx, sy, sw, sh)
			if strings.HasPrefix(n.ID, "shot:") || strings.HasPrefix(n.ID, "ref:") {
				stroke := "#c9cec0"
				lw := 1.0
				if strings.TrimPrefix(n.ID, "shot:") == bc.selectedID && bc.selectedID != "" {
					stroke = "#58734a"
					lw = 2.5
				}
				ctx.Set("strokeStyle", stroke)
				ctx.Set("lineWidth", lw)
				ctx.Call("strokeRect", sx, sy, sw, sh)
			}
		case "line":
			color := n.Color
			if color == "" {
				color = "#8c9b80"
			}
			ctx.Set("strokeStyle", color)
			ctx.Set("lineWidth", math.Max(1.2, 2.0*bc.zoom))
			ctx.Call("beginPath")
			ctx.Call("moveTo", toSX(n.X1), toSY(n.Y1))
			ctx.Call("lineTo", toSX(n.X2), toSY(n.Y2))
			ctx.Call("stroke")
		case "image":
			sx := toSX(n.X)
			sy := toSY(n.Y + n.Height)
			sw := n.Width * bc.zoom
			sh := n.Height * bc.zoom
			if sx+sw < -40 || sx > cw+40 || sy+sh < -40 || sy > ch+40 {
				continue
			}
			ctx.Set("fillStyle", "#202b25")
			ctx.Call("fillRect", sx, sy, sw, sh)
			if bc.imgReady[n.Src] {
				if img, ok := bc.images[n.Src]; ok && img.Truthy() {
					iw := img.Get("naturalWidth").Float()
					ih := img.Get("naturalHeight").Float()
					if iw > 0 && ih > 0 {
						scale := math.Min(sw/iw, sh/ih)
						dw, dh := iw*scale, ih*scale
						ctx.Call("drawImage", img, sx+(sw-dw)/2, sy+(sh-dh)/2, dw, dh)
					}
				}
			}
		case "label":
			if n.Text == "" {
				continue
			}
			sx := toSX(n.X)
			sy := toSY(n.Y)
			if sx < -300 || sx > cw+40 || sy < -40 || sy > ch+40 {
				continue
			}
			fontSize := math.Max(9, math.Min(16, 12*bc.zoom))
			weight := "600"
			if strings.HasPrefix(n.ID, "lane-label:") {
				fontSize = math.Max(10, math.Min(18, 13*bc.zoom))
				weight = "700"
			}
			ctx.Set("font", fmt.Sprintf("%s %.1fpx Inter, system-ui, sans-serif", weight, fontSize))
			color := n.Color
			if color == "" {
				color = "#27342d"
			}
			ctx.Set("fillStyle", color)
			ctx.Call("fillText", n.Text, sx, sy)
		}
	}

	ctx.Set("strokeStyle", "#d5d9cc")
	ctx.Set("lineWidth", 2)
	ctx.Call("strokeRect", 1, 1, cw-2, ch-2)
	ctx.Call("restore")
}

func (bc *canvasBoardClient) Dispose() {
	if bc == nil || bc.disposed {
		return
	}
	for _, fn := range bc.imgFuncs {
		fn.Release()
	}
	bc.imgFuncs = nil
	bc.eventScope.Dispose()
}
