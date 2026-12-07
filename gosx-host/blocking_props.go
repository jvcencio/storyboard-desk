package main

import (
	"fmt"
	"math"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/scene"
)

const (
	blockingMaxProps     = 12
	blockingPropMinScale = 0.4
	blockingPropMaxScale = 3.0
)

// blockingProp is a movable, named 3D set piece on the blocking stage.
type blockingProp struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Kind   string  `json:"kind"`
	X      float64 `json:"x"`
	Z      float64 `json:"z"`
	Yaw    float64 `json:"yaw"`
	Scale  float64 `json:"scale"`
	Colour string  `json:"colour"`
}

// blockingPropKinds defines the cinematic stage prop library.
var blockingPropKinds = []blockingChoice{
	{"table", "Table", "table"},
	{"chair", "Chair", "chair"},
	{"desk", "Desk", "desk"},
	{"crate", "Crate", "crate"},
	{"doorway", "Doorway", "doorway"},
	{"car", "Car", "car"},
	{"lamp", "Lamp", "floor lamp"},
	{"pillar", "Pillar", "pillar"},
}

var blockingPropDefaultColours = map[string]string{
	"table":   "#8c6244",
	"chair":   "#a07855",
	"desk":    "#7b553b",
	"crate":   "#b58a57",
	"doorway": "#6f7780",
	"car":     "#4b6a8a",
	"lamp":    "#c99d4b",
	"pillar":  "#9b9589",
}

func blockingPropKindLabel(kind string) string {
	key := blockingChoiceKey(blockingPropKinds, kind)
	for _, opt := range blockingPropKinds {
		if opt.Key == key {
			return opt.Label
		}
	}
	return "Prop"
}

func blockingPropKindPhrase(kind string) string {
	key := blockingChoiceKey(blockingPropKinds, kind)
	for _, opt := range blockingPropKinds {
		if opt.Key == key && opt.Phrase != "" {
			return opt.Phrase
		}
	}
	return "prop"
}

// addBlockingProp appends a named stage prop with an unused identity and a free
// spot on the stage.
func addBlockingProp(spec blockingScene, kind string) (blockingScene, error) {
	if len(spec.Props) >= blockingMaxProps {
		return spec, fmt.Errorf("A blocking scene supports up to %d stage props", blockingMaxProps)
	}
	key := blockingChoiceKey(blockingPropKinds, kind)
	ids := map[string]bool{}
	for _, prop := range spec.Props {
		ids[prop.ID] = true
	}
	prop := blockingProp{
		Kind:   key,
		Scale:  1.0,
		Colour: blockingPropDefaultColours[key],
	}
	if prop.Colour == "" {
		prop.Colour = "#8c6244"
	}
	for n := 1; n <= 99; n++ {
		if id := fmt.Sprintf("prop-%d", n); !ids[id] {
			prop.ID = id
			prop.Name = fmt.Sprintf("%s %d", blockingPropKindLabel(key), n)
			break
		}
	}
	for _, spot := range [][2]float64{
		{0, -1.5}, {2.2, -1.5}, {-2.2, -1.5},
		{0, 1.5}, {2.2, 1.5}, {-2.2, 1.5},
		{3.6, 0}, {-3.6, 0}, {0, -3.2}, {2.5, -3.2}, {-2.5, -3.2},
	} {
		free := true
		for _, actor := range spec.Actors {
			if math.Hypot(actor.X-spot[0], actor.Z-spot[1]) < 0.9 {
				free = false
				break
			}
		}
		for _, other := range spec.Props {
			if math.Hypot(other.X-spot[0], other.Z-spot[1]) < 1.1 {
				free = false
				break
			}
		}
		if free {
			prop.X, prop.Z = spot[0], spot[1]
			break
		}
	}
	spec.Props = append(append([]blockingProp{}, spec.Props...), prop)
	return spec, nil
}

func removeBlockingProp(spec blockingScene, index int) (blockingScene, error) {
	if index < 0 || index >= len(spec.Props) {
		return spec, fmt.Errorf("Choose a stage prop in this scene to remove")
	}
	props := append([]blockingProp{}, spec.Props[:index]...)
	spec.Props = append(props, spec.Props[index+1:]...)
	return spec, nil
}

func blockingPropStudyDocs(props []blockingProp) []ProjectDocument {
	if len(props) == 0 {
		return nil
	}
	docs := make([]ProjectDocument, 0, len(props))
	for _, prop := range props {
		docs = append(docs, ProjectDocument{
			"id":          rawValue(prop.ID),
			"name":        rawValue(prop.Name),
			"kind":        rawValue(blockingChoiceKey(blockingPropKinds, prop.Kind)),
			"kind_phrase": rawValue(blockingPropKindPhrase(prop.Kind)),
			"colour":      rawValue(prop.Colour),
			"colour_name": rawValue(colourName(prop.Colour)),
			"x":           rawValue(prop.X),
			"z":           rawValue(prop.Z),
			"yaw":         rawValue(prop.Yaw),
			"scale":       rawValue(prop.Scale),
		})
	}
	return docs
}

// blockingPropNodes emits multi-part shadow-casting 3D geometry and Plan-view
// floor footprint markers for each movable stage prop.
func blockingPropNodes(spec blockingScene, baseClay scene.CustomMaterial, guideOverlay scene.OverlayMode, overlayOrder int) []scene.Node {
	if len(spec.Props) == 0 {
		return nil
	}
	nodes := make([]scene.Node, 0, len(spec.Props)*7)
	for _, prop := range spec.Props {
		scale := prop.Scale
		if scale < blockingPropMinScale {
			scale = 1.0
		}
		yawRad := prop.Yaw * math.Pi / 180
		sinY, cosY := math.Sincos(yawRad)
		place := func(lx, ly, lz float64) scene.Vector3 {
			sx, sy, sz := lx*scale, ly*scale, lz*scale
			wx := prop.X + sx*cosY + sz*sinY
			wz := prop.Z - sx*sinY + sz*cosY
			return scene.Vec3(wx, sy, wz)
		}
		clay := baseClay
		clay.Color = prop.Colour
		clay.Uniforms = map[string]any{"baseColor": blockingColourUniform(prop.Colour)}
		rotY := scene.Euler{Y: yawRad}

		addBox := func(part string, lx, ly, lz, w, h, d float64, mat scene.Material) {
			nodes = append(nodes, scene.Mesh{
				ID:            prop.ID + "-" + part,
				Position:      place(lx, ly, lz),
				Rotation:      rotY,
				Geometry:      scene.BoxGeometry{Width: 1, Height: 1, Depth: 1},
				Scale:         scene.Vec3(w*scale, h*scale, d*scale),
				CastShadow:    true,
				ReceiveShadow: true,
				Material:      mat,
			})
		}
		addCyl := func(part string, lx, ly, lz, rTop, rBot, h float64, rot scene.Euler, mat scene.Material) {
			nodes = append(nodes, scene.Mesh{
				ID:            prop.ID + "-" + part,
				Position:      place(lx, ly, lz),
				Rotation:      rot,
				Geometry:      scene.CylinderGeometry{RadiusTop: rTop * scale, RadiusBottom: rBot * scale, Height: h * scale, Segments: 14},
				CastShadow:    true,
				ReceiveShadow: true,
				Material:      mat,
			})
		}

		var footW, footD float64
		switch blockingChoiceKey(blockingPropKinds, prop.Kind) {
		case "chair":
			footW, footD = 0.52, 0.52
			addBox("seat", 0, 0.45, 0, 0.48, 0.06, 0.48, clay)
			addBox("back", 0, 0.74, -0.21, 0.48, 0.52, 0.06, clay)
			for idx, leg := range [][2]float64{{-0.2, -0.2}, {0.2, -0.2}, {-0.2, 0.2}, {0.2, 0.2}} {
				addBox(fmt.Sprintf("leg-%d", idx), leg[0], 0.21, leg[1], 0.05, 0.42, 0.05, clay)
			}
		case "desk":
			footW, footD = 1.65, 0.8
			addBox("top", 0, 0.75, 0, 1.6, 0.07, 0.78, clay)
			addBox("ped-l", -0.58, 0.36, 0, 0.38, 0.72, 0.7, clay)
			addBox("ped-r", 0.58, 0.36, 0, 0.38, 0.72, 0.7, clay)
			addBox("modesty", 0, 0.48, -0.3, 0.82, 0.44, 0.05, clay)
		case "crate":
			footW, footD = 0.9, 0.9
			addBox("body", 0, 0.42, 0, 0.84, 0.84, 0.84, clay)
			addBox("rim", 0, 0.86, 0, 0.9, 0.06, 0.9, clay)
		case "doorway":
			footW, footD = 1.35, 0.28
			addBox("jamb-l", -0.56, 1.1, 0, 0.14, 2.2, 0.22, clay)
			addBox("jamb-r", 0.56, 1.1, 0, 0.14, 2.2, 0.22, clay)
			addBox("lintel", 0, 2.27, 0, 1.32, 0.16, 0.24, clay)
			addBox("sill", 0, 0.03, 0, 1.26, 0.06, 0.24, clay)
		case "car":
			footW, footD = 1.85, 4.1
			wheelMat := scene.StandardMaterial{Color: "#262a2e", Roughness: 0.92}
			glassMat := scene.StandardMaterial{Color: "#354556", Roughness: 0.28}
			addBox("chassis", 0, 0.62, 0, 1.8, 0.68, 4.0, clay)
			addBox("cabin", 0, 1.24, -0.18, 1.54, 0.58, 2.0, glassMat)
			wheelRot := scene.Euler{Y: yawRad, Z: math.Pi / 2}
			for idx, wh := range [][2]float64{{-0.88, 1.22}, {0.88, 1.22}, {-0.88, -1.22}, {0.88, -1.22}} {
				addCyl(fmt.Sprintf("wheel-%d", idx), wh[0], 0.34, wh[1], 0.34, 0.34, 0.24, wheelRot, wheelMat)
			}
		case "lamp":
			footW, footD = 0.52, 0.52
			shadeMat := scene.StandardMaterial{Color: "#f7dfa8", Roughness: 0.6, Emissive: 0.45}
			addCyl("base", 0, 0.03, 0, 0.22, 0.24, 0.06, rotY, clay)
			addCyl("stem", 0, 0.85, 0, 0.03, 0.035, 1.62, rotY, clay)
			addCyl("shade", 0, 1.78, 0, 0.16, 0.28, 0.34, rotY, shadeMat)
		case "pillar":
			footW, footD = 0.68, 0.68
			addBox("plinth", 0, 0.12, 0, 0.66, 0.24, 0.66, clay)
			addCyl("shaft", 0, 1.38, 0, 0.23, 0.26, 2.3, rotY, clay)
			addBox("capital", 0, 2.6, 0, 0.66, 0.16, 0.66, clay)
		default: // "table"
			footW, footD = 1.45, 0.85
			addBox("top", 0, 0.76, 0, 1.4, 0.07, 0.8, clay)
			for idx, leg := range [][2]float64{{-0.62, -0.32}, {0.62, -0.32}, {-0.62, 0.32}, {0.62, 0.32}} {
				addBox(fmt.Sprintf("leg-%d", idx), leg[0], 0.36, leg[1], 0.06, 0.72, 0.06, clay)
			}
		}

		// Floor footprint guide using GoSX Overlay mode (zero Z-fighting at Y=0).
		nodes = append(nodes, scene.Mesh{
			ID:            prop.ID + "-mark",
			Position:      scene.Vec3(prop.X, 0, prop.Z),
			Rotation:      rotY,
			Geometry:      scene.PlaneGeometry{Width: (footW + 0.12) * scale, Height: (footD + 0.12) * scale},
			CastShadow:    false,
			ReceiveShadow: false,
			Overlay:       guideOverlay,
			OverlayOrder:  overlayOrder,
			Material:      scene.StandardMaterial{Color: prop.Colour, Roughness: 1, Opacity: scene.Float(0.28)},
		})
	}
	return nodes
}

func stagePropsEditor(form FormView, fields map[string]string, props []blockingProp) gosx.Node {
	quickButtons := make([]any, 0, len(blockingPropKinds))
	for _, opt := range blockingPropKinds {
		quickButtons = append(quickButtons, el("button",
			attrs("type", "submit", "name", "op", "value", "add-prop."+opt.Key, "class", "button secondary"),
			txt("+ "+opt.Label),
		))
	}

	cards := make([]any, 0, len(props))
	for i, prop := range props {
		prefix := fmt.Sprintf("prop.%d.", i)
		items := []any{
			hidden(prefix+"id", prop.ID),
			blockingField(form, "Name", prefix+"name", fields[prefix+"name"], "text"),
			blockingSelect(form, "Type", prefix+"kind", fields[prefix+"kind"], blockingPropKinds),
			blockingField(form, "Across · m", prefix+"x", fields[prefix+"x"], "number"),
			blockingField(form, "Depth · m", prefix+"z", fields[prefix+"z"], "number"),
			blockingField(form, "Turn · °", prefix+"yaw", fields[prefix+"yaw"], "number"),
			blockingField(form, "Scale", prefix+"scale", fields[prefix+"scale"], "number"),
			blockingField(form, "Colour", prefix+"colour", fields[prefix+"colour"], "color"),
			el("button",
				attrs("type", "submit", "name", "op", "value", fmt.Sprintf("remove-prop.%d", i), "class", "button secondary blocking-remove", "aria-label", "Remove "+prop.Name),
				txt("Remove prop"),
			),
		}
		cards = append(cards, cls("fieldset", "blocking-prop", el("legend", txt(prop.Name)), fragment(items...)))
	}

	summaryText := fmt.Sprintf("Stage props (%d)", len(props))
	detailAttrs := attrs("class", "blocking-previs blocking-props", "data-blocking-props", "true")
	if len(props) > 0 {
		detailAttrs = append(detailAttrs, attrs("open", "open")...)
	}
	body := []any{
		el("summary", txt(summaryText)),
		cls("p", "fine", txt("Place movable set pieces on the stage. Props cast shadows, drag in Plan view, and flow into the blocking prompt legend.")),
	}
	if len(props) < blockingMaxProps {
		body = append(body, cls("div", "blocking-prop-quickbar", fragment(quickButtons...)))
	}
	if len(cards) > 0 {
		body = append(body, fragment(cards...))
	}
	return el("details", append([]any{detailAttrs}, body...)...)
}
