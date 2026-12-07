package main

import (
	_ "embed"
	"math"
	"strconv"
	"sync"

	"m31labs.dev/gosx/scene"
)

// The stage has two Selena materials.
//
// BlockingClay shades every figure like a clay maquette under a softbox: a
// wrapped key light, a sky and floor fill, and a rim that separates the figure
// from the backdrop. Scene3D gives it the live camera position and the
// direction towards the key light, so a figure needs one uniform, its colour,
// and a pose change only moves meshes.
//
// BlockingMarks is a transparent sheet just above the floor. It draws the
// metre grid and the stage edge, anti-aliased by the pixel footprint and faded
// with distance, and in Plan view the shot camera with its field of view.
//
// Shadows come from one Scene3D shadow map for the key light. Every figure
// part casts into it. The floor is a standard material and receives it;
// BlockingClay reads the same map through the Selena lighting module, so a
// raised arm shadows the chest and one figure shadows the next.
//
//go:embed shaders/stage.sel.json
var blockingShaderArtifact []byte

type blockingMaterialSet struct {
	clay, marks scene.CustomMaterial
	err         error
}

// blockingMaterials loads both precompiled Selena materials once per process.
// If a browser cannot build a Selena program, Scene3D draws the embedded
// standard material instead: the figure's own colour, and nothing for the marks.
var blockingMaterials = sync.OnceValue(func() blockingMaterialSet {
	set, hidden := blockingMaterialSet{}, 0.0
	artifact, err := scene.DecodeSelenaArtifact(blockingShaderArtifact)
	if err != nil {
		set.err = err
		return set
	}
	set.clay, _, set.err = scene.MaterialFromSelenaArtifact(artifact, scene.SelenaMaterialOptions{
		Material: "BlockingClay", Standard: scene.StandardMaterial{Color: "#b98a6a", Roughness: 1}})
	if set.err != nil {
		return set
	}
	set.marks, _, set.err = scene.MaterialFromSelenaArtifact(artifact, scene.SelenaMaterialOptions{
		Material: "BlockingMarks",
		Standard: scene.StandardMaterial{Color: "#000000", Opacity: &hidden, BlendMode: scene.BlendAlpha},
		Uniforms: map[string]any{
			"stage":      []float32{blockingStageHalfWidth, blockingStageHalfDepth, 0, 0},
			"shotCamera": []float32{0, 0, 0, -1},
			"lens":       []float32{0.5, 14},
		},
	})
	return set
})

const (
	blockingStageHalfWidth = 8.0 // actors stand within ±8 m across
	blockingStageHalfDepth = 5.0 // and ±5 m in depth
	// The key light's shadow map covers the whole floor, so a smaller floor
	// gives each figure more of the map. The fog hides the edge at 20 m.
	blockingFloorSize      = 40.0
	blockingBackdropColour = "#eeeadd"
	blockingFloorColour    = "#d6cfbe"
	blockingSeatColour     = "#a79d88"
)

// blockingLights are the key-light positions, named the way a lighting diagram
// names them: relative to the shot camera. Azimuth 0 is at the camera, -90 at
// camera left, 180 behind the subject. Because the light follows the camera,
// the phrase the prompt uses stays true when the camera pans.
var blockingLights = []blockingChoice{
	{"key-left", "Key from camera left", ""},
	{"key-right", "Key from camera right", "The key light comes from camera right, above."},
	{"front", "Front light", "The light comes from the camera position."},
	{"side-left", "Side light from the left", "A low side light comes from camera left."},
	{"side-right", "Side light from the right", "A low side light comes from camera right."},
	{"back", "Back light", "The figures are backlit: the light comes from behind them, towards the camera."},
	{"top", "Top light", "The light comes from directly above."},
}

var blockingLightAngles = map[string][2]float64{
	"key-left": {-45, 42}, "key-right": {45, 42}, "front": {0, 30}, "side-left": {-90, 22},
	"side-right": {90, 22}, "back": {155, 35}, "top": {0, 82},
}

// blockingCameraGround returns the shot camera's forward and right directions
// on the floor. Pan 0 looks along -Z; a positive pan turns towards -X.
func blockingCameraGround(camera blockingCamera) (forward, right point3) {
	sin, cos := math.Sincos(camera.Pan * math.Pi / 180)
	return point3{-sin, 0, -cos}, point3{cos, 0, -sin}
}

// blockingKeyLight returns the direction from the stage towards the key light.
func blockingKeyLight(spec blockingScene) point3 {
	angles := blockingLightAngles[blockingChoiceKey(blockingLights, spec.Light)]
	azimuth, elevation := angles[0]*math.Pi/180, angles[1]*math.Pi/180
	forward, right := blockingCameraGround(spec.Camera)
	flat := right.times(math.Sin(azimuth)).minus(forward.times(math.Cos(azimuth)))
	return flat.times(math.Cos(elevation)).plus(point3{0, math.Sin(elevation), 0})
}

// blockingLimbRotation turns a cylinder, which Scene3D builds along +Y, to lie
// along direction. Scene3D rotates about X first and then about Y.
func blockingLimbRotation(direction point3) scene.Euler {
	u := direction.unit()
	return scene.Euler{X: math.Acos(math.Max(-1, math.Min(1, u.Y))), Y: math.Atan2(u.X, u.Z)}
}

func blockingColourUniform(colour string) []float32 {
	n, _ := strconv.ParseUint(colour[1:], 16, 32)
	return []float32{float32(n>>16&255) / 255, float32(n>>8&255) / 255, float32(n&255) / 255}
}

func blockingRender(spec blockingScene, aspect, view string, images storyboardImages) (scene.Props, error) {
	materials := blockingMaterials()
	if materials.err != nil {
		return scene.Props{}, materials.err
	}
	var custom scene.CustomMaterial
	var shaderTarget string
	if view == "camera" && spec.Shader.active() {
		var err error
		custom, err = spec.Shader.compile(images)
		if err != nil {
			return scene.Props{}, err
		}
		shaderTarget = spec.Shader.Target
	}
	at := func(p point3) scene.Vector3 { return scene.Vec3(p.X, p.Y, p.Z) }

	plan := 0.0
	if view == "plan" {
		plan = 1
	}
	_, setLook := blockingSetLookFor(spec.SetPreset)
	ratio := blockingAspect(aspect)
	props := scene.Props{Label: "Shot blocking", AriaLabel: "Shot blocking stage", Width: 960, Height: 600,
		Responsive: scene.Bool(true), FillHeight: scene.Bool(true), AutoRotate: scene.Bool(false), DragToRotate: scene.Bool(false),
		// A poster must look the same on every machine, so quality never adapts.
		AdaptiveQuality: scene.Bool(false),
		// Scene3D caps a shadow map at 1024 pixels a side unless the scene asks.
		Shadows:   scene.Shadows{MaxPixels: scene.ShadowMaxPixels4096},
		MaxPixels: 960 * 960, Stats: scene.Bool(false), Background: setLook.backdrop,
		// Naming the fill here also stops Scene3D adding its own cool fill
		// light. The fog melts the far floor into the backdrop, like a studio
		// cyclorama; Plan view looks straight down and has none.
		Environment: scene.Environment{AmbientColor: setLook.ambientColor, AmbientIntensity: setLook.ambientInt, SkyColor: setLook.skyColor, SkyIntensity: setLook.skyInt,
			GroundColor: setLook.groundColor, GroundIntensity: setLook.groundInt, FogColor: setLook.fogColor, FogDensity: setLook.fogDensity * (1 - plan)},
		UnsupportedMessage: "The 3D preview needs WebGPU or WebGL 2. You can still edit and save positions below.",
		Camera: scene.PerspectiveCamera{Position: scene.Vec3(spec.Camera.X, spec.Camera.Y, spec.Camera.Z), Rotation: scene.Euler{X: spec.Camera.Tilt * math.Pi / 180, Y: spec.Camera.Pan * math.Pi / 180},
			FOV: spec.Camera.verticalFOV(ratio), Near: .1, Far: 100}}
	if view == "plan" {
		props.OrthographicCamera = &scene.OrthographicCamera{Position: scene.Vec3(0, 15, 0), Rotation: scene.Euler{X: -math.Pi / 2}, Left: -8, Right: 8, Top: 5, Bottom: -5, Near: .1, Far: 100}
	}
	toLight := blockingKeyLight(spec)
	if view == "camera" && shaderTarget != "frame" {
		if sky := blockingSkyFor(spec, toLight); sky != nil {
			props.Environment.Sky = sky
			if spec.SetPreset == "" && spec.SkyPreset != "" && spec.SkyPreset != "studio" {
				if skyIR := (scene.Props{Environment: scene.Environment{Sky: sky}}).SceneIR().Environment.Sky; skyIR != nil && skyIR.HorizonColor != "" {
					props.Background = skyIR.HorizonColor
				}
			}
		}
	}
	nodes := []scene.Node{
		scene.DirectionalLight{ID: "key-light", Color: setLook.keyColor, Intensity: setLook.keyIntensity, Direction: at(toLight.times(-1)),
			CastShadow: true, ShadowSize: 4096, ShadowBias: 0.0012, ShadowSoftness: 0.02},
		scene.HemisphereLight{ID: "fill-light", SkyColor: setLook.skyColor, GroundColor: setLook.groundColor, Intensity: setLook.fillIntensity},
	}
	if shaderTarget == "frame" {
		// The XZ plane faces the overhead camera. Its UVs span the entire
		// poster, independently of the shot lens, actor positions and format.
		props.OrthographicCamera = &scene.OrthographicCamera{Position: scene.Vec3(0, 2, 0), Rotation: scene.Euler{X: -math.Pi / 2}, Left: -ratio, Right: ratio, Top: 1, Bottom: -1, Near: .1, Far: 100}
		nodes = append(nodes, scene.Mesh{ID: "shader-frame", Geometry: scene.PlaneGeometry{Width: 2 * ratio, Height: 2}, Material: custom})
		props.Graph = scene.NewGraph(nodes...)
		props.Environment.FogDensity = 0
		return props, nil
	}
	props.ControlZoom = scene.Bool(true)
	props.ControlPan = scene.Bool(true)
	props.PostFX = blockingPostFX(spec, view, shaderTarget)
	forward, _ := blockingCameraGround(spec.Camera)
	marks := materials.marks
	marks.Uniforms = map[string]any{
		"stage":      []float32{blockingStageHalfWidth, blockingStageHalfDepth, 0, float32(plan)},
		"shotCamera": []float32{float32(spec.Camera.X), float32(spec.Camera.Z), float32(forward.X), float32(forward.Z)},
		// Half the horizontal view of a 36 mm wide frame, and how far to draw it.
		"lens": []float32{float32(18 / spec.Camera.Lens), 14},
	}
	floor, err := blockingSetFloorMaterial(spec.SetPreset)
	if err != nil {
		return scene.Props{}, err
	}
	if shaderTarget == "floor" {
		floor = custom
	}
	guideOverlay := scene.OverlayBias
	actorMarkOrder := 2
	if view == "plan" {
		guideOverlay = scene.OverlayAlways
		actorMarkOrder = 3
	}
	nodes = append(nodes,
		scene.Mesh{ID: "stage-floor", Geometry: scene.PlaneGeometry{Width: blockingFloorSize, Height: blockingFloorSize},
			Material: floor, ReceiveShadow: true},
		scene.Mesh{ID: "stage-marks", Geometry: scene.PlaneGeometry{Width: blockingFloorSize, Height: blockingFloorSize},
			Material: marks, Position: scene.Vec3(0, 0, 0), Overlay: guideOverlay, OverlayOrder: 1},
	)

	for _, actor := range spec.Actors {
		clay := materials.clay
		clay.Color = actor.Colour
		clay.Uniforms = map[string]any{"baseColor": blockingColourUniform(actor.Colour)}
		if shaderTarget == "actors" {
			clay = custom
		}
		figure := poseFigure(actor)
		ball := func(id string, centre point3, radius float64, segments int) {
			nodes = append(nodes, scene.Mesh{ID: id, Material: clay, Position: at(centre), CastShadow: true,
				Geometry: scene.SphereGeometry{Radius: radius, Segments: segments}})
		}
		for _, bone := range figure.Bones {
			id := actor.ID + "-" + bone.Part
			nodes = append(nodes, scene.Mesh{ID: id, Material: clay, Position: at(bone.A.plus(bone.B).times(0.5)), Rotation: blockingLimbRotation(bone.B.minus(bone.A)), CastShadow: true,
				// Rounded, so the same limb in another pose is the same
				// geometry and the preview can send a transform alone.
				Geometry: scene.CylinderGeometry{RadiusTop: bone.Radius, RadiusBottom: bone.Radius, Height: math.Round(bone.A.distance(bone.B)*1e4) / 1e4, Segments: 12}})
			// A ball at the far end rounds the limb into the next one.
			ball(id+"-joint", bone.B, bone.Radius, 12)
			if bone.Part == "shoulders" {
				ball(actor.ID+"-shoulders-cap", bone.A, bone.Radius, 12)
			}
		}
		for _, part := range figure.Balls {
			ball(actor.ID+"-"+part.Part, part.C, part.Radius, 16)
		}
		if blockingChoiceKey(blockingPoses, actor.Pose) == "sit" {
			// A plain block to sit on, so a seated figure does not float. It
			// is a stand-in: the shot's own text says what the seat is.
			for _, part := range figure.Balls {
				if part.Part != "pelvis" {
					continue
				}
				side, top := 0.44*actor.Height/figureHeight, part.C.Y-part.Radius*0.8
				nodes = append(nodes, scene.Mesh{ID: actor.ID + "-seat", Position: scene.Vec3(part.C.X, top/2, part.C.Z), Rotation: scene.Euler{Y: actor.Heading * math.Pi / 180},
					Geometry: scene.BoxGeometry{Width: 1, Height: 1, Depth: 1}, Scale: scene.Vec3(side, top, side), CastShadow: true, ReceiveShadow: true,
					Material: scene.StandardMaterial{Color: blockingSeatColour, Roughness: 1}})
			}
		}
		// A ring in the actor's colour marks the spot, as tape marks a stage.
		reach := 0.36 * actor.Height / figureHeight
		nodes = append(nodes, scene.Mesh{ID: actor.ID + "-mark", Position: scene.Vec3(actor.X, 0, actor.Z),
			Geometry:      scene.RingGeometry(reach, reach+0.045, 40, 1, 0, 2*math.Pi),
			CastShadow:    false,
			ReceiveShadow: false,
			Overlay:       guideOverlay,
			OverlayOrder:  actorMarkOrder,
			Material:      scene.StandardMaterial{Color: actor.Colour, Roughness: 1, Emissive: 0.5}})
	}
	nodes = append(nodes, blockingPropNodes(spec, materials.clay, guideOverlay, actorMarkOrder)...)

	if atlas, badgeNodes := blockingActorBadgeAtlas(spec, view); len(badgeNodes) > 0 {
		props.TextAtlases = []scene.TextAtlas{atlas}
		nodes = append(nodes, badgeNodes...)
	}
	if view == "plan" {
		nodes = append(nodes, blockingActorDestMarks(spec)...)
		nodes = append(nodes, blockingCameraMotionMarks(spec)...)
		nodes = append(nodes, blockingStageSlate(spec))
	}

	props.Graph = scene.NewGraph(nodes...)
	return props, nil
}

func blockingAspect(aspect string) float64 {
	switch aspect {
	case "9:16":
		return 9.0 / 16
	case "1:1":
		return 1
	}
	return 16.0 / 9
}

// Send zero coordinates explicitly. The compatibility camera loader supplies a
// default position for omitted coordinates, which would offset the Plan view.
func blockingCameraPayload(props scene.Props) map[string]any {
	camera := props.Camera
	result := map[string]any{"kind": "perspective", "x": camera.Position.X, "y": camera.Position.Y, "z": camera.Position.Z,
		"rotationX": camera.Rotation.X, "rotationY": camera.Rotation.Y, "rotationZ": camera.Rotation.Z, "fov": camera.FOV, "near": camera.Near, "far": camera.Far}
	if plan := props.OrthographicCamera; plan != nil {
		result = map[string]any{"kind": "orthographic", "x": plan.Position.X, "y": plan.Position.Y, "z": plan.Position.Z,
			"rotationX": plan.Rotation.X, "rotationY": plan.Rotation.Y, "rotationZ": plan.Rotation.Z, "left": plan.Left, "right": plan.Right, "top": plan.Top, "bottom": plan.Bottom, "zoom": 1, "near": plan.Near, "far": plan.Far}
	}
	return result
}
