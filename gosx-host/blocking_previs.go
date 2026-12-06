package main

import (
	_ "embed"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/motion"
	"m31labs.dev/gosx/scene"
)

//go:embed shaders/sets.sel.json
var blockingSetShaderArtifact []byte

type blockingDOF struct {
	Enabled       bool    `json:"enabled"`
	FocusDistance float64 `json:"focus_distance"`
	FStop         float64 `json:"f_stop"`
}

func (d *blockingDOF) active() bool {
	return d != nil && d.Enabled
}

const (
	blockingDOFMinDistance = 0.5
	blockingDOFMaxDistance = 50.0
	blockingDOFMinFStop    = 1.2
	blockingDOFMaxFStop    = 22.0
	blockingDOFDefaultStop = 2.8
)

// blockingSetPresets lists the stage environment looks. The default ("studio")
// is stored as "" so legacy blocking scenes keep identical bytes.
var blockingSetPresets = []blockingChoice{
	{"studio", "Studio Cyc", ""},
	{"porch", "Ranch Porch", "Set on a weathered timber ranch porch with warm afternoon light."},
	{"street", "City Street", "Set on an urban city street with worn asphalt pavement."},
	{"desert", "Open Desert", "Set in an open arid desert with wind-rippled sand and bright sun."},
	{"night", "Night Stage", "Set on a dark concrete night exterior stage with cool ambient fill."},
}

type blockingSetLook struct {
	materialName  string
	fallbackFloor string
	fallbackRough float64
	backdrop      string
	ambientColor  string
	ambientInt    float64
	skyColor      string
	skyInt        float64
	groundColor   string
	groundInt     float64
	fogColor      string
	fogDensity    float64
	keyColor      string
	keyIntensity  float64
	fillIntensity float64
}

var blockingSetLooks = map[string]blockingSetLook{
	"studio": {
		fallbackFloor: blockingFloorColour,
		fallbackRough: 1.0,
		backdrop:      blockingBackdropColour,
		ambientColor:  "#ffffff",
		ambientInt:    0.1,
		skyColor:      "#f6f3ec",
		skyInt:        0.08,
		groundColor:   "#b3ab9b",
		groundInt:     0.04,
		fogColor:      blockingBackdropColour,
		fogDensity:    0.03,
		keyColor:      "#fff4e4",
		keyIntensity:  3.0,
		fillIntensity: 0.22,
	},
	"porch": {
		materialName:  "SetPorchWood",
		fallbackFloor: "#8a5e3c",
		fallbackRough: 0.78,
		backdrop:      "#e8d7be",
		ambientColor:  "#fff3e0",
		ambientInt:    0.14,
		skyColor:      "#f8ead2",
		skyInt:        0.12,
		groundColor:   "#7c5c40",
		groundInt:     0.06,
		fogColor:      "#e4d1b6",
		fogDensity:    0.024,
		keyColor:      "#ffe3bc",
		keyIntensity:  3.2,
		fillIntensity: 0.26,
	},
	"street": {
		materialName:  "SetStreetAsphalt",
		fallbackFloor: "#494d54",
		fallbackRough: 0.82,
		backdrop:      "#cfd6de",
		ambientColor:  "#e8eef5",
		ambientInt:    0.12,
		skyColor:      "#dce4ed",
		skyInt:        0.10,
		groundColor:   "#3d4147",
		groundInt:     0.05,
		fogColor:      "#c8d0da",
		fogDensity:    0.028,
		keyColor:      "#f2f5fa",
		keyIntensity:  2.9,
		fillIntensity: 0.24,
	},
	"desert": {
		materialName:  "SetDesertSand",
		fallbackFloor: "#d2ad78",
		fallbackRough: 0.90,
		backdrop:      "#ebd8b3",
		ambientColor:  "#fff6e2",
		ambientInt:    0.15,
		skyColor:      "#f8ebd0",
		skyInt:        0.12,
		groundColor:   "#b88e57",
		groundInt:     0.08,
		fogColor:      "#e7d2ab",
		fogDensity:    0.022,
		keyColor:      "#fff0cc",
		keyIntensity:  3.5,
		fillIntensity: 0.28,
	},
	"night": {
		materialName:  "SetNightConcrete",
		fallbackFloor: "#2c323b",
		fallbackRough: 0.72,
		backdrop:      "#161b24",
		ambientColor:  "#9bb4d9",
		ambientInt:    0.08,
		skyColor:      "#253145",
		skyInt:        0.10,
		groundColor:   "#151921",
		groundInt:     0.04,
		fogColor:      "#141922",
		fogDensity:    0.035,
		keyColor:      "#c9dcff",
		keyIntensity:  2.4,
		fillIntensity: 0.18,
	},
}

type blockingSetMaterialCache struct {
	materials map[string]scene.CustomMaterial
	err       error
}

// blockingSetMaterials decodes the precompiled Selena set surface materials
// once per process. Each material compiles as a standard PBR Surface hook so
// it automatically receives the key light's shadow map and scene fog.
var blockingSetMaterials = sync.OnceValue(func() blockingSetMaterialCache {
	cache := blockingSetMaterialCache{materials: map[string]scene.CustomMaterial{}}
	artifact, err := scene.DecodeSelenaArtifact(blockingSetShaderArtifact)
	if err != nil {
		cache.err = err
		return cache
	}
	for key, look := range blockingSetLooks {
		if look.materialName == "" {
			continue
		}
		mat, _, err := scene.MaterialFromSelenaArtifact(artifact, scene.SelenaMaterialOptions{
			Material: look.materialName,
			Standard: scene.StandardMaterial{Color: look.fallbackFloor, Roughness: look.fallbackRough},
		})
		if err != nil {
			cache.err = err
			return cache
		}
		cache.materials[key] = mat
	}
	return cache
})

func blockingSetLookFor(preset string) (string, blockingSetLook) {
	key := blockingChoiceKey(blockingSetPresets, preset)
	if look, ok := blockingSetLooks[key]; ok {
		return key, look
	}
	return "studio", blockingSetLooks["studio"]
}

func blockingSetFloorMaterial(preset string) (scene.Material, error) {
	key, look := blockingSetLookFor(preset)
	if look.materialName == "" {
		return scene.StandardMaterial{Color: look.fallbackFloor, Roughness: look.fallbackRough}, nil
	}
	cache := blockingSetMaterials()
	if cache.err != nil {
		return nil, cache.err
	}
	return cache.materials[key], nil
}

func clampBlockingFloat(v, low, high float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return low
	}
	return min(max(v, low), high)
}

// blockingActorDistance returns the 3D distance from the camera to an actor's
// upper chest/head focal target in metres.
func blockingActorDistance(cam blockingCamera, actor blockingActor) float64 {
	targetY := actor.Height * 0.75
	dx := actor.X - cam.X
	dy := targetY - cam.Y
	dz := actor.Z - cam.Z
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

func defaultBlockingFocusDistance(spec blockingScene) float64 {
	if len(spec.Actors) == 0 {
		return 7.0
	}
	dist := blockingActorDistance(spec.Camera, spec.Actors[0])
	return math.Round(clampBlockingFloat(dist, blockingDOFMinDistance, blockingDOFMaxDistance)*100) / 100
}

// blockingDOFEffect derives Scene3D's depth-of-field parameters from a 36 mm
// full-frame focal length (mm), focus distance (metres), and lens f-stop.
// Calibrated so a 50 mm lens at f/2.8 produces an aperture multiplier near
// GoSX's 0.04 cinematic default while wider stops increase background bokeh.
func blockingDOFEffect(cam blockingCamera, dof blockingDOF) scene.DOF {
	lens := clampBlockingFloat(cam.Lens, 18, 100)
	fstop := clampBlockingFloat(dof.FStop, blockingDOFMinFStop, blockingDOFMaxFStop)
	focus := clampBlockingFloat(dof.FocusDistance, blockingDOFMinDistance, blockingDOFMaxDistance)
	aperture := clampBlockingFloat((lens/(36.0*fstop))*0.09, 0.002, 0.25)
	maxBlur := clampBlockingFloat(3.0+(lens/(fstop*6.0)), 2.0, 14.0)
	return scene.DOF{
		FocusDistance: float32(focus),
		Aperture:      float32(aperture),
		MaxBlur:       float32(maxBlur),
	}
}

// blockingPostFX builds the optical 36 mm DOF + ACES tonemap chain for Camera
// view when depth of field is enabled.
func blockingPostFX(spec blockingScene, view, shaderTarget string) scene.PostFX {
	if view != "camera" || shaderTarget == "frame" || !spec.DOF.active() {
		return scene.PostFX{}
	}
	return scene.PostFX{
		Effects: []scene.PostEffect{
			blockingDOFEffect(spec.Camera, *spec.DOF),
			scene.Tonemap{Mode: scene.TonemapACES, Exposure: 1.0},
		},
	}
}

// blockingPreviewCommands computes the incremental Scene3D update commands
// between two rendered states. When only optical DOF numbers changed on an
// active DOF+Tonemap chain, it emits an in-place SetPostEffectParamsCommand so
// focus pulls never rebuild post-processing pipelines.
func blockingPreviewCommands(previous, next scene.Props) []scene.Command {
	prevIR, nextIR := previous.SceneIR(), next.SceneIR()
	commands := scene.DiffScene(prevIR, nextIR, scene.DiffOptions{PatchTransforms: true}).Commands
	if prevDOF, ok := blockingSingleDOF(prevIR.PostEffects); ok {
		if nextDOF, ok := blockingSingleDOF(nextIR.PostEffects); ok && prevDOF != nextDOF {
			patch, err := scene.SetPostEffectParamsCommand([]scene.PostEffectPatch{
				{
					Kind: scene.PostEffectKindDOF,
					Params: map[string]float64{
						"focusDistance": nextDOF.FocusDistance,
						"aperture":      nextDOF.Aperture,
						"maxBlur":       nextDOF.MaxBlur,
					},
				},
			})
			if err == nil {
				replaced := false
				for i, cmd := range commands {
					if cmd.Kind == scene.CommandSetPostEffects {
						commands[i] = patch
						replaced = true
						break
					}
				}
				if !replaced {
					commands = append(commands, patch)
				}
			}
		}
	}
	return append(commands, scene.Command{Kind: scene.CommandSetCamera, Data: blockingCameraPayload(next)})
}

func blockingSingleDOF(effects []scene.PostEffectIR) (scene.DOFIR, bool) {
	if len(effects) != 2 {
		return scene.DOFIR{}, false
	}
	dof, okDOF := effects[0].(scene.DOFIR)
	_, okTone := effects[1].(scene.TonemapIR)
	return dof, okDOF && okTone
}

// blockingCameraTimeline compiles a finite Scene3D timeline tweening the shot
// camera from spec.Camera to spec.CameraEnd over the shot duration.
func blockingCameraTimeline(spec blockingScene, aspect string, seconds float64) *scene.Timeline {
	if spec.CameraEnd == nil || !finite(seconds) || seconds <= 0 {
		return nil
	}
	ratio := blockingAspect(aspect)
	span := time.Duration(math.Round(min(seconds, 86400) * float64(time.Second)))
	if span <= 0 {
		span = 5 * time.Second
	}
	ease := motion.Ease{Kind: motion.EaseInOutPow, Args: []float64{2}}
	return scene.NewTimeline("shot-camera").At(0,
		scene.Tween{Camera: true, Property: "x", From: spec.Camera.X, To: spec.CameraEnd.X, Duration: span, Ease: ease},
		scene.Tween{Camera: true, Property: "y", From: spec.Camera.Y, To: spec.CameraEnd.Y, Duration: span, Ease: ease},
		scene.Tween{Camera: true, Property: "z", From: spec.Camera.Z, To: spec.CameraEnd.Z, Duration: span, Ease: ease},
		scene.Tween{Camera: true, Property: "rotationX", From: spec.Camera.Tilt * math.Pi / 180, To: spec.CameraEnd.Tilt * math.Pi / 180, Duration: span, Ease: ease},
		scene.Tween{Camera: true, Property: "rotationY", From: spec.Camera.Pan * math.Pi / 180, To: spec.CameraEnd.Pan * math.Pi / 180, Duration: span, Ease: ease},
		scene.Tween{Camera: true, Property: "fov", From: spec.Camera.verticalFOV(ratio), To: spec.CameraEnd.verticalFOV(ratio), Duration: span, Ease: ease},
	)
}

func blockingHasActorMove(spec blockingScene) bool {
	for _, actor := range spec.Actors {
		if actor.MoveTo != nil {
			return true
		}
	}
	return false
}

// blockingActorTimeline compiles a companion Scene3D timeline tweening moving
// actor floor marks and nameplate badges along their start -> end blocking
// paths on the shared shot-motion playhead.
func blockingActorTimeline(spec blockingScene, seconds float64) *scene.Timeline {
	if !blockingHasActorMove(spec) || !finite(seconds) || seconds <= 0 {
		return nil
	}
	span := time.Duration(math.Round(min(seconds, 86400) * float64(time.Second)))
	if span <= 0 {
		span = 5 * time.Second
	}
	ease := motion.Ease{Kind: motion.EaseInOutPow, Args: []float64{2}}
	var tweens []scene.Tween
	for _, actor := range spec.Actors {
		if actor.MoveTo == nil {
			continue
		}
		markID := actor.ID + "-mark"
		badgeID := actor.ID + "-badge-mark"
		reach := 0.36 * actor.Height / figureHeight
		badgeOffset := reach + 0.18
		tweens = append(tweens,
			scene.Tween{Node: markID, Property: "x", From: actor.X, To: actor.MoveTo.X, Duration: span, Ease: ease},
			scene.Tween{Node: markID, Property: "z", From: actor.Z, To: actor.MoveTo.Z, Duration: span, Ease: ease},
			scene.Tween{Node: markID, Property: "rotationY", From: actor.Heading * math.Pi / 180, To: actor.MoveTo.Heading * math.Pi / 180, Duration: span, Ease: ease},
			scene.Tween{Node: badgeID, Property: "x", From: actor.X, To: actor.MoveTo.X, Duration: span, Ease: ease},
			scene.Tween{Node: badgeID, Property: "z", From: actor.Z + badgeOffset, To: actor.MoveTo.Z + badgeOffset, Duration: span, Ease: ease},
		)
	}
	if len(tweens) == 0 {
		return nil
	}
	return scene.NewTimeline("shot-actors").At(0, tweens...)
}

// blockingActorDestMarks builds subtle non-shadow-casting destination rings
// (<actorID>-dest-mark) and floor path ribbons (<actorID>-path-mark) in Plan
// view so directors see each actor's start -> end walk path at a glance.
func blockingActorDestMarks(spec blockingScene) []scene.Node {
	var nodes []scene.Node
	destOpacity := 0.55
	pathOpacity := 0.42
	for _, actor := range spec.Actors {
		if actor.MoveTo == nil {
			continue
		}
		reach := 0.36 * actor.Height / figureHeight
		destRadius := reach * 0.85
		nodes = append(nodes, scene.Mesh{
			ID:         actor.ID + "-dest-mark",
			Position:   scene.Vec3(actor.MoveTo.X, 0.009, actor.MoveTo.Z),
			Rotation:   scene.Euler{Y: actor.MoveTo.Heading * math.Pi / 180},
			Geometry:   scene.RingGeometry(destRadius, destRadius+0.04, 32, 1, 0, 2*math.Pi),
			CastShadow: false,
			Material: scene.StandardMaterial{
				Color:     actor.Colour,
				Roughness: 1,
				Emissive:  0.4,
				Opacity:   &destOpacity,
				BlendMode: scene.BlendAlpha,
			},
		})
		dx := actor.MoveTo.X - actor.X
		dz := actor.MoveTo.Z - actor.Z
		if dist := math.Hypot(dx, dz); dist > 0.05 {
			nodes = append(nodes, scene.Mesh{
				ID:         actor.ID + "-path-mark",
				Position:   scene.Vec3((actor.X+actor.MoveTo.X)/2, 0.007, (actor.Z+actor.MoveTo.Z)/2),
				Rotation:   scene.Euler{Y: math.Atan2(dx, dz)},
				Geometry:   scene.PlaneGeometry{Width: 0.055, Height: dist},
				CastShadow: false,
				Material: scene.StandardMaterial{
					Color:     actor.Colour,
					Roughness: 1,
					Emissive:  0.35,
					Opacity:   &pathOpacity,
					BlendMode: scene.BlendAlpha,
				},
			})
		}
	}
	return nodes
}

// blockingCameraAt returns the perspective camera sampled along the animated
// camera timeline at atSeconds. Without a camera move it returns spec.Camera.
func blockingCameraAt(spec blockingScene, aspect string, seconds, atSeconds float64) scene.PerspectiveCamera {
	ratio := blockingAspect(aspect)
	cam := scene.PerspectiveCamera{
		Position: scene.Vec3(spec.Camera.X, spec.Camera.Y, spec.Camera.Z),
		Rotation: scene.Euler{X: spec.Camera.Tilt * math.Pi / 180, Y: spec.Camera.Pan * math.Pi / 180},
		FOV:      spec.Camera.verticalFOV(ratio),
		Near:     0.1,
		Far:      100,
	}
	plan := blockingCameraTimeline(spec, aspect, seconds)
	if plan == nil || !finite(atSeconds) || atSeconds <= 0 {
		return cam
	}
	cmds, err := plan.Sample(atSeconds)
	if err != nil {
		return cam
	}
	for _, cmd := range cmds {
		if cmd.Kind != scene.CommandSetCamera {
			continue
		}
		data, ok := cmd.Data.(map[string]float64)
		if !ok {
			continue
		}
		if v, ok := data["x"]; ok {
			cam.Position.X = v
		}
		if v, ok := data["y"]; ok {
			cam.Position.Y = v
		}
		if v, ok := data["z"]; ok {
			cam.Position.Z = v
		}
		if v, ok := data["rotationX"]; ok {
			cam.Rotation.X = v
		}
		if v, ok := data["rotationY"]; ok {
			cam.Rotation.Y = v
		}
		if v, ok := data["fov"]; ok {
			cam.FOV = v
		}
	}
	return cam
}

// blockingActorBadgeAtlas builds one shared TextAtlas containing each actor's
// nameplate plus flat non-shadow-casting floor badge meshes ("-badge-mark") so
// staged actors stay identifiable without disturbing shadow or prop invariants.
func blockingActorBadgeAtlas(spec blockingScene) (scene.TextAtlas, []scene.Node) {
	labels := make([]string, len(spec.Actors))
	for i, actor := range spec.Actors {
		labels[i] = actor.Name
	}
	atlas := scene.TextAtlas{
		ID:         "actor-badges",
		Labels:     labels,
		CellWidth:  256,
		CellHeight: 64,
		Color:      "#fffdf6",
		Background: "#223028",
		Padding:    0.14,
	}
	if atlas.Validate() != nil || len(spec.Actors) == 0 {
		return scene.TextAtlas{}, nil
	}
	tex := atlas.Texture()
	nodes := make([]scene.Node, 0, len(spec.Actors))
	for i, actor := range spec.Actors {
		reach := 0.36 * actor.Height / figureHeight
		nodes = append(nodes, scene.Mesh{
			ID:       actor.ID + "-badge-mark",
			Position: scene.Vec3(actor.X, 0.011, actor.Z+reach+0.18),
			Rotation: scene.Euler{X: -math.Pi / 2},
			Geometry: atlas.Quad(i, 0.68, 0.17),
			Material: scene.StandardMaterial{
				Color:     "#ffffff",
				Texture:   tex,
				BlendMode: scene.BlendAlpha,
				Roughness: 1,
				Emissive:  0.35,
			},
		})
	}
	return atlas, nodes
}

// blockingStageSlate builds an in-scene Text3D slate marker along the front
// edge of the stage in Plan view showing the active set preset, lens, and move.
func blockingStageSlate(spec blockingScene) scene.Text3D {
	presetKey, _ := blockingSetLookFor(spec.SetPreset)
	presetLabel := "STUDIO CYC"
	for _, opt := range blockingSetPresets {
		if opt.Key == presetKey {
			presetLabel = strings.ToUpper(opt.Label)
			break
		}
	}
	lensText := fmt.Sprintf("%gmm", math.Round(spec.Camera.Lens*10)/10)
	if spec.CameraEnd != nil {
		lensText += fmt.Sprintf(" -> %gmm", math.Round(spec.CameraEnd.Lens*10)/10)
	}
	if spec.DOF.active() {
		lensText += fmt.Sprintf(" · f/%g @ %gm", math.Round(spec.DOF.FStop*10)/10, math.Round(spec.DOF.FocusDistance*10)/10)
	}
	return scene.Text3D{
		ID:            "stage-slate",
		Text:          presetLabel + " · " + lensText,
		Position:      scene.Vec3(0, 0.014, blockingStageHalfDepth+0.45),
		Width:         4.4,
		Height:        0.48,
		Font:          "600 32px sans-serif",
		Color:         "#35483d",
		Align:         "center",
		TextureWidth:  512,
		TextureHeight: 64,
	}
}

func blockingSetPhrase(spec blockingScene) string {
	key := blockingChoiceKey(blockingSetPresets, spec.SetPreset)
	for _, option := range blockingSetPresets {
		if option.Key == key {
			return option.Phrase
		}
	}
	return ""
}

// blockingCameraMovePhrase describes the animated 3D camera move in concise
// cinematography terms for AI generation prompts.
func blockingCameraMovePhrase(spec blockingScene) string {
	if spec.CameraEnd == nil {
		return ""
	}
	start, end := spec.Camera, *spec.CameraEnd
	parts := []string{}
	if dz := end.Z - start.Z; dz < -0.1 {
		parts = append(parts, "dolly in")
	} else if dz > 0.1 {
		parts = append(parts, "dolly out")
	}
	if dx := end.X - start.X; dx < -0.1 {
		parts = append(parts, "truck left")
	} else if dx > 0.1 {
		parts = append(parts, "truck right")
	}
	if dy := end.Y - start.Y; dy > 0.1 {
		parts = append(parts, "crane up")
	} else if dy < -0.1 {
		parts = append(parts, "crane down")
	}
	if dpan := end.Pan - start.Pan; dpan > 1 {
		parts = append(parts, "pan left")
	} else if dpan < -1 {
		parts = append(parts, "pan right")
	}
	if dtilt := end.Tilt - start.Tilt; dtilt > 1 {
		parts = append(parts, "tilt up")
	} else if dtilt < -1 {
		parts = append(parts, "tilt down")
	}
	if dlens := end.Lens - start.Lens; dlens > 1 {
		parts = append(parts, fmt.Sprintf("zoom in from %gmm to %gmm", math.Round(start.Lens*10)/10, math.Round(end.Lens*10)/10))
	} else if dlens < -1 {
		parts = append(parts, fmt.Sprintf("zoom out from %gmm to %gmm", math.Round(start.Lens*10)/10, math.Round(end.Lens*10)/10))
	}
	if len(parts) == 0 {
		return "Camera move: locked frame holding steady across the shot."
	}
	return "Camera move: " + strings.Join(parts, ", ") + "."
}

// blockingDOFPhrase describes optical depth of field when enabled.
func blockingDOFPhrase(spec blockingScene) string {
	if !spec.DOF.active() {
		return ""
	}
	return fmt.Sprintf("Optical depth of field: 36mm %gmm lens at f/%g focused at %g m.",
		math.Round(spec.Camera.Lens*10)/10,
		math.Round(spec.DOF.FStop*10)/10,
		math.Round(spec.DOF.FocusDistance*10)/10)
}

// blockingStageZone names a floor position in plain stage-blocking words.
func blockingStageZone(x, z float64) string {
	horiz := "center"
	if x < -0.6 {
		horiz = "left"
	} else if x > 0.6 {
		horiz = "right"
	}
	if z < -1.2 {
		return "upstage " + horiz
	}
	if z > 1.2 {
		return "downstage " + horiz
	}
	if horiz == "center" {
		return "center"
	}
	return "stage " + horiz
}

// blockingActorMovePhrase describes animated actor blocking paths in concise
// terms for AI generation prompts and blocking legends.
func blockingActorMovePhrase(spec blockingScene) string {
	parts := []string{}
	for _, actor := range spec.Actors {
		if actor.MoveTo == nil {
			continue
		}
		fromZone := blockingStageZone(actor.X, actor.Z)
		toZone := blockingStageZone(actor.MoveTo.X, actor.MoveTo.Z)
		dist := math.Hypot(actor.MoveTo.X-actor.X, actor.MoveTo.Z-actor.Z)
		switch {
		case fromZone != toZone:
			parts = append(parts, fmt.Sprintf("%s moves from %s to %s", actor.Name, fromZone, toZone))
		case dist >= 0.15:
			parts = append(parts, fmt.Sprintf("%s moves across %s", actor.Name, toZone))
		case math.Abs(actor.MoveTo.Heading-actor.Heading) >= 5:
			parts = append(parts, fmt.Sprintf("%s turns at %s", actor.Name, toZone))
		default:
			parts = append(parts, fmt.Sprintf("%s holds mark at %s", actor.Name, toZone))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Actor movement: " + strings.Join(parts, "; ") + "."
}

// blockingPrompt returns the combined previs cinematography prompt clauses
// (set environment, animated camera move, actor movement, and optical DOF) for a blockingScene.
func blockingPrompt(spec blockingScene) string {
	clauses := []string{}
	for _, clause := range []string{blockingSetPhrase(spec), blockingCameraMovePhrase(spec), blockingActorMovePhrase(spec), blockingDOFPhrase(spec)} {
		if clause != "" {
			clauses = append(clauses, clause)
		}
	}
	return strings.Join(clauses, " ")
}

func blockingFlagOn(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "1", "on", "yes":
		return true
	}
	return false
}

func cameraMoveEditor(form FormView, fields map[string]string) gosx.Node {
	enabled := blockingFlagOn(form.value("camera_move", fields["camera_move"]))
	open := attrs()
	hasErr := false
	for _, axis := range []string{"x", "y", "z", "pan", "tilt", "lens"} {
		if form.fieldError("camera_end."+axis) != "" {
			hasErr = true
			break
		}
	}
	if enabled || hasErr {
		open = attrs("open", "open")
	}
	checked := attrs()
	if enabled {
		checked = attrs("checked", "checked")
	}
	items := []any{
		cls("label", "blocking-check",
			el("input", attrs("type", "checkbox", "name", "camera_move", "value", "true"), checked),
			txt("Animate camera move over shot duration")),
		cls("div", "previs-actions",
			el("button", attrs("type", "button", "class", "button secondary", "data-camera-copy-end", "true"), txt("Copy start to end"))),
	}
	for _, field := range [][2]string{{"x", "End Across · m"}, {"y", "End Height · m"}, {"z", "End Distance · m"}, {"pan", "End Pan · °"}, {"tilt", "End Tilt · °"}, {"lens", "End Lens · mm"}} {
		items = append(items, blockingField(form, field[1], "camera_end."+field[0], fields["camera_end."+field[0]], "number"))
	}
	return el("details", attrs("class", "blocking-previs"), open,
		el("summary", txt("Camera move (End frame)")),
		cls("div", "previs-grid", fragment(items...)),
		el("p", attrs("class", "fine"), txt("Scrub Shot time in Camera view to preview the 3D move.")))
}

func dofEditor(form FormView, fields map[string]string) gosx.Node {
	enabled := blockingFlagOn(form.value("dof.enabled", fields["dof.enabled"]))
	open := attrs()
	if enabled || form.fieldError("dof.focus_distance") != "" || form.fieldError("dof.f_stop") != "" {
		open = attrs("open", "open")
	}
	checked := attrs()
	if enabled {
		checked = attrs("checked", "checked")
	}
	return el("details", attrs("class", "blocking-previs"), open,
		el("summary", txt("Optical 36 mm Depth of Field")),
		cls("div", "previs-grid",
			cls("label", "blocking-check",
				el("input", attrs("type", "checkbox", "name", "dof.enabled", "value", "true"), checked),
				txt("Enable 36 mm DOF + ACES tonemap")),
			cls("div", "previs-actions",
				el("button", attrs("type", "button", "class", "button secondary", "data-dof-autofocus", "true"), txt("Auto-focus on selected actor"))),
			blockingField(form, "Focus distance · m", "dof.focus_distance", fields["dof.focus_distance"], "number"),
			blockingField(form, "Aperture · f-stop", "dof.f_stop", fields["dof.f_stop"], "number")),
		el("p", attrs("class", "fine"), txt("Applies full-frame 36 mm blur and ACES filmic tonemapping in Camera view.")))
}

func actorMoveEditor(form FormView, fields map[string]string, index int, actor blockingActor) gosx.Node {
	prefix := fmt.Sprintf("actor.%d.", index)
	endX := form.value(prefix+"end_x", fields[prefix+"end_x"])
	endZ := form.value(prefix+"end_z", fields[prefix+"end_z"])
	endHeading := form.value(prefix+"end_heading", fields[prefix+"end_heading"])
	open := attrs()
	if endX != "" || endZ != "" || endHeading != "" ||
		form.fieldError(prefix+"end_x") != "" || form.fieldError(prefix+"end_z") != "" || form.fieldError(prefix+"end_heading") != "" {
		open = attrs("open", "open")
	}
	endInput := func(label, key, value, placeholder string) gosx.Node {
		return form.label(label, key, el("input", attrs("type", "number", "name", key, "value", value, "placeholder", placeholder, "step", "any"), form.validationAttrs(key)))
	}
	return el("details", attrs("class", "blocking-actor-move"), open,
		el("summary", txt("Walk path (End mark)")),
		cls("div", "actor-move-grid",
			endInput("End Across · m", prefix+"end_x", endX, formatBlockingFloat(actor.X)),
			endInput("End Depth · m", prefix+"end_z", endZ, formatBlockingFloat(actor.Z)),
			endInput("End Facing · °", prefix+"end_heading", endHeading, formatBlockingFloat(actor.Heading)),
			cls("div", "actor-move-actions",
				el("button", attrs("type", "button", "class", "button secondary", "data-actor-clear-move", strconv.Itoa(index)), txt("Clear walk")))))
}

func formatBlockingFloat(n float64) string {
	return strconv.FormatFloat(n, 'f', -1, 64)
}
