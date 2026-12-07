package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

type blockingActorMove struct {
	X       float64 `json:"x"`
	Z       float64 `json:"z"`
	Heading float64 `json:"heading"`
}

type blockingActor struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	X       float64 `json:"x"`
	Z       float64 `json:"z"`
	Heading float64 `json:"heading"`
	Height  float64 `json:"height"`
	Colour  string  `json:"colour"`
	// Pose, Arms and Look name options of blockingPoses, blockingArms and
	// blockingLooks. The default option is stored as "", so a scene saved
	// before poses existed keeps its bytes, and its poster stays current.
	Pose   string             `json:"pose,omitempty"`
	Arms   string             `json:"arms,omitempty"`
	Look   string             `json:"look,omitempty"`
	MoveTo *blockingActorMove `json:"move_to,omitempty"`
}

// blockingActorChoices are the optional actor keys this editor owns. A key the
// actor no longer sets is removed from the stored record.
var blockingActorChoices = []string{"pose", "arms", "look"}

type blockingCamera struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Z    float64 `json:"z"`
	Pan  float64 `json:"pan"`
	Tilt float64 `json:"tilt"`
	Lens float64 `json:"lens"`
}

var cameraMinPosition = point3{-15, 0.5, 1}
var cameraMaxPosition = point3{15, 10, 18}

type blockingScene struct {
	Version  int             `json:"version"`
	Material string          `json:"material"`
	Actors   []blockingActor `json:"actors"`
	Props    []blockingProp  `json:"props,omitempty"`
	Camera   blockingCamera  `json:"camera"`
	// Light names an option of blockingLights; the default is stored as "".
	Light     string          `json:"light,omitempty"`
	Shader    *blockingShader `json:"shader,omitempty"`
	CameraEnd *blockingCamera `json:"camera_end,omitempty"`
	DOF       *blockingDOF    `json:"dof,omitempty"`
	// SetPreset names an option of blockingSetPresets; the default ("studio") is stored as "".
	SetPreset string `json:"set_preset,omitempty"`
	// SkyPreset names an option of blockingSkyPresets; the default ("auto") is stored as "".
	SkyPreset string `json:"sky_preset,omitempty"`
}

var blockingID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
var blockingColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func defaultBlockingScene() blockingScene {
	return blockingScene{Version: 1, Material: "selena-matte-v1",
		Actors: []blockingActor{
			{ID: "actor-a", Name: "Actor A", X: -1, Z: 0, Heading: 20, Height: 1.75, Colour: "#bd754b"},
			{ID: "actor-b", Name: "Actor B", X: 1, Z: -0.5, Heading: -25, Height: 1.8, Colour: "#56857c"}},
		Camera: blockingCamera{Y: 2.2, Z: 7, Tilt: -8, Lens: 35}}
}

func readBlockingScene(shot ProjectDocument) (blockingScene, error) {
	if len(shot["blocking_scene"]) == 0 || nullJSON(shot["blocking_scene"]) {
		return defaultBlockingScene(), nil
	}
	var spec blockingScene
	if err := json.Unmarshal(shot["blocking_scene"], &spec); err != nil {
		return spec, fmt.Errorf("This blocking scene could not be opened")
	}
	if spec.Version != 1 || spec.Material != "selena-matte-v1" {
		return spec, fmt.Errorf("This blocking scene needs a newer editor")
	}
	_, fields := decodeBlockingFields(blockingFields(spec))
	if len(fields) != 0 {
		return spec, fmt.Errorf("This blocking scene has unsupported positions or camera settings")
	}
	return spec, nil
}

func blockingFields(spec blockingScene) map[string]string {
	fields := map[string]string{
		"actor_count": strconv.Itoa(len(spec.Actors)),
		"prop_count":  strconv.Itoa(len(spec.Props)),
	}
	put := func(name string, n float64) { fields[name] = strconv.FormatFloat(n, 'f', -1, 64) }
	for i, prop := range spec.Props {
		prefix := fmt.Sprintf("prop.%d.", i)
		fields[prefix+"id"] = prop.ID
		fields[prefix+"name"] = prop.Name
		fields[prefix+"kind"] = blockingChoiceKey(blockingPropKinds, prop.Kind)
		fields[prefix+"colour"] = prop.Colour
		put(prefix+"x", prop.X)
		put(prefix+"z", prop.Z)
		put(prefix+"yaw", prop.Yaw)
		scale := prop.Scale
		if scale == 0 {
			scale = 1.0
		}
		put(prefix+"scale", scale)
	}
	for i, actor := range spec.Actors {
		prefix := fmt.Sprintf("actor.%d.", i)
		fields[prefix+"id"], fields[prefix+"name"], fields[prefix+"colour"] = actor.ID, actor.Name, actor.Colour
		put(prefix+"x", actor.X)
		put(prefix+"z", actor.Z)
		put(prefix+"heading", actor.Heading)
		put(prefix+"height", actor.Height)
		fields[prefix+"pose"] = blockingChoiceKey(blockingPoses, actor.Pose)
		fields[prefix+"arms"] = blockingChoiceKey(blockingArms, actor.Arms)
		fields[prefix+"look"] = blockingChoiceKey(blockingLooks, actor.Look)
		if actor.MoveTo != nil {
			put(prefix+"end_x", actor.MoveTo.X)
			put(prefix+"end_z", actor.MoveTo.Z)
			put(prefix+"end_heading", actor.MoveTo.Heading)
		} else {
			fields[prefix+"end_x"] = ""
			fields[prefix+"end_z"] = ""
			fields[prefix+"end_heading"] = ""
		}
	}
	put("camera.x", spec.Camera.X)
	put("camera.y", spec.Camera.Y)
	put("camera.z", spec.Camera.Z)
	put("camera.pan", spec.Camera.Pan)
	put("camera.tilt", spec.Camera.Tilt)
	put("camera.lens", spec.Camera.Lens)
	fields["light"] = blockingChoiceKey(blockingLights, spec.Light)
	fields["set_preset"] = blockingChoiceKey(blockingSetPresets, spec.SetPreset)
	fields["sky_preset"] = blockingChoiceKey(blockingSkyPresets, spec.SkyPreset)
	endCamera := spec.Camera
	if spec.CameraEnd != nil {
		fields["camera_move"] = "true"
		endCamera = *spec.CameraEnd
	} else {
		fields["camera_move"] = ""
	}
	put("camera_end.x", endCamera.X)
	put("camera_end.y", endCamera.Y)
	put("camera_end.z", endCamera.Z)
	put("camera_end.pan", endCamera.Pan)
	put("camera_end.tilt", endCamera.Tilt)
	put("camera_end.lens", endCamera.Lens)
	if spec.DOF.active() {
		fields["dof.enabled"] = "true"
		put("dof.focus_distance", spec.DOF.FocusDistance)
		put("dof.f_stop", spec.DOF.FStop)
	} else {
		fields["dof.enabled"] = ""
		put("dof.focus_distance", defaultBlockingFocusDistance(spec))
		put("dof.f_stop", blockingDOFDefaultStop)
	}
	fields["shader_target"], fields["shader_source"] = "frame", ""
	if spec.Shader != nil {
		fields["shader_target"], fields["shader_source"] = spec.Shader.Target, spec.Shader.Source
		textureFields(fields, spec.Shader.Textures)
	}
	return fields
}

func decodeBlockingFields(values map[string]string) (blockingScene, map[string]string) {
	spec := blockingScene{Version: 1, Material: "selena-matte-v1"}
	fields := map[string]string{}
	num := func(name string, low, high float64) float64 {
		n, err := strconv.ParseFloat(values[name], 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < low || n > high {
			fields[name] = fmt.Sprintf("Enter a number between %g and %g.", low, high)
		}
		return n
	}
	// choice reads one option. A form that does not send the field keeps the
	// default, and the default is stored as "".
	choice := func(name string, options []blockingChoice) string {
		value := values[name]
		if value == "" || value == options[0].Key {
			return ""
		}
		if blockingChoiceKey(options, value) != value {
			fields[name] = "Choose one of the listed options."
		}
		return value
	}
	count, err := strconv.Atoi(values["actor_count"])
	if err != nil || count < 1 || count > 8 {
		fields["actor_count"] = "A blocking scene supports 1–8 actors."
		return spec, fields
	}
	ids := map[string]bool{}
	for i := 0; i < count; i++ {
		prefix := fmt.Sprintf("actor.%d.", i)
		actor := blockingActor{ID: values[prefix+"id"], Name: values[prefix+"name"], Colour: values[prefix+"colour"]}
		if !blockingID.MatchString(actor.ID) || ids[actor.ID] {
			fields[prefix+"id"] = "Actor identities must be valid and unique."
		}
		ids[actor.ID] = true
		if len(actor.Name) == 0 || len(actor.Name) > 80 {
			fields[prefix+"name"] = "Name the actor using up to 80 characters."
		}
		if !blockingColour.MatchString(actor.Colour) {
			fields[prefix+"colour"] = "Choose an actor colour."
		}
		actor.X = num(prefix+"x", -8, 8)
		actor.Z = num(prefix+"z", -5, 5)
		actor.Heading = num(prefix+"heading", -180, 180)
		actor.Height = num(prefix+"height", 1, 2.5)
		actor.Pose = choice(prefix+"pose", blockingPoses)
		actor.Arms = choice(prefix+"arms", blockingArms)
		actor.Look = choice(prefix+"look", blockingLooks)
		endXRaw := strings.TrimSpace(values[prefix+"end_x"])
		endZRaw := strings.TrimSpace(values[prefix+"end_z"])
		endHeadingRaw := strings.TrimSpace(values[prefix+"end_heading"])
		if endXRaw != "" || endZRaw != "" || endHeadingRaw != "" {
			move := blockingActorMove{X: actor.X, Z: actor.Z, Heading: actor.Heading}
			if endXRaw != "" {
				move.X = num(prefix+"end_x", -8, 8)
			}
			if endZRaw != "" {
				move.Z = num(prefix+"end_z", -5, 5)
			}
			if endHeadingRaw != "" {
				move.Heading = num(prefix+"end_heading", -180, 180)
			}
			actor.MoveTo = &move
		}
		spec.Actors = append(spec.Actors, actor)
	}
	if rawPropCount := strings.TrimSpace(values["prop_count"]); rawPropCount != "" {
		propCount, perr := strconv.Atoi(rawPropCount)
		if perr != nil || propCount < 0 || propCount > blockingMaxProps {
			fields["prop_count"] = fmt.Sprintf("A blocking scene supports 0–%d stage props.", blockingMaxProps)
		} else if propCount > 0 {
			propIDs := map[string]bool{}
			for i := 0; i < propCount; i++ {
				prefix := fmt.Sprintf("prop.%d.", i)
				prop := blockingProp{
					ID:     values[prefix+"id"],
					Name:   values[prefix+"name"],
					Kind:   blockingChoiceKey(blockingPropKinds, values[prefix+"kind"]),
					Colour: values[prefix+"colour"],
				}
				if !blockingID.MatchString(prop.ID) || propIDs[prop.ID] {
					fields[prefix+"id"] = "Stage prop identities must be valid and unique."
				}
				propIDs[prop.ID] = true
				if len(strings.TrimSpace(prop.Name)) == 0 || len(prop.Name) > 80 {
					fields[prefix+"name"] = "Name the stage prop using up to 80 characters."
				}
				if rawKind := strings.TrimSpace(values[prefix+"kind"]); rawKind != "" && blockingChoiceKey(blockingPropKinds, rawKind) != rawKind {
					fields[prefix+"kind"] = "Choose one of the listed prop types."
				}
				if !blockingColour.MatchString(prop.Colour) {
					fields[prefix+"colour"] = "Choose a stage prop colour."
				}
				prop.X = num(prefix+"x", -8, 8)
				prop.Z = num(prefix+"z", -5, 5)
				prop.Yaw = num(prefix+"yaw", -180, 180)
				prop.Scale = num(prefix+"scale", blockingPropMinScale, blockingPropMaxScale)
				spec.Props = append(spec.Props, prop)
			}
		}
	}
	spec.Light = choice("light", blockingLights)
	spec.SetPreset = choice("set_preset", blockingSetPresets)
	spec.SkyPreset = choice("sky_preset", blockingSkyPresets)
	if src, present := values["shader_source"]; present {
		// Native form submissions use CRLF, while the textarea API uses LF.
		// Store one representation so preview, save and capture agree.
		src = strings.ReplaceAll(src, "\r\n", "\n")
		if strings.TrimSpace(src) == "" {
			src = ""
		}
		target := values["shader_target"]
		if target == "" {
			target = "frame"
		}
		if len(src) > blockingShaderLimit {
			fields["shader_source"] = "Keep the Selena source within 32 KiB."
		}
		if src != "" && blockingChoiceKey(shaderTargets, target) != target {
			fields["shader_target"] = "Choose a shader target."
		}
		spec.Shader = &blockingShader{Target: target, Source: src}
		if src != "" {
			textures, err := readTextureRows(values)
			if err != nil {
				fields["shader_source"] = err.Error()
			}
			spec.Shader.Textures = textures
		}
	}
	spec.Camera = blockingCamera{X: num("camera.x", cameraMinPosition.X, cameraMaxPosition.X), Y: num("camera.y", cameraMinPosition.Y, cameraMaxPosition.Y), Z: num("camera.z", cameraMinPosition.Z, cameraMaxPosition.Z),
		Pan: num("camera.pan", -90, 90), Tilt: num("camera.tilt", -60, 20), Lens: num("camera.lens", 18, 100)}
	if blockingFlagOn(values["camera_move"]) {
		endCam := blockingCamera{
			X:    num("camera_end.x", cameraMinPosition.X, cameraMaxPosition.X),
			Y:    num("camera_end.y", cameraMinPosition.Y, cameraMaxPosition.Y),
			Z:    num("camera_end.z", cameraMinPosition.Z, cameraMaxPosition.Z),
			Pan:  num("camera_end.pan", -90, 90),
			Tilt: num("camera_end.tilt", -60, 20),
			Lens: num("camera_end.lens", 18, 100),
		}
		spec.CameraEnd = &endCam
	}
	if blockingFlagOn(values["dof.enabled"]) {
		spec.DOF = &blockingDOF{
			Enabled:       true,
			FocusDistance: num("dof.focus_distance", blockingDOFMinDistance, blockingDOFMaxDistance),
			FStop:         num("dof.f_stop", blockingDOFMinFStop, blockingDOFMaxFStop),
		}
	}
	return spec, fields
}

func blockingVersion(shot ProjectDocument, aspect string) string {
	digest := sha256.Sum256(rawValue([]json.RawMessage{rawOr(shot, "blocking_scene", nil), rawValue(aspect)}))
	return hex.EncodeToString(digest[:])
}

// Merge owned fields into the stored document so future metadata, including
// unknown large numbers in actors and camera records, retains its JSON value.
func mergeBlockingScene(old json.RawMessage, spec blockingScene) json.RawMessage {
	previous := ProjectDocument{}
	_ = json.Unmarshal(old, &previous)
	if previous == nil {
		previous = ProjectDocument{}
	}
	known := ProjectDocument{}
	_ = json.Unmarshal(rawValue(spec), &known)
	camera := object(previous, "camera")
	if camera == nil {
		camera = ProjectDocument{}
	}
	for key, value := range object(known, "camera") {
		camera[key] = value
	}
	actors := []ProjectDocument{}
	for _, actor := range list(known, "actors") {
		merged := ProjectDocument{}
		for _, prior := range list(previous, "actors") {
			if shotText(prior, "id") == shotText(actor, "id") {
				merged = prior
				break
			}
		}
		for key, value := range actor {
			merged[key] = value
		}
		for _, key := range blockingActorChoices {
			if _, set := actor[key]; !set {
				delete(merged, key) // back to the default option
			}
		}
		if moveRaw, set := actor["move_to"]; set {
			moveEnd := object(merged, "move_to")
			if moveEnd == nil {
				moveEnd = ProjectDocument{}
			}
			var incoming ProjectDocument
			_ = json.Unmarshal(moveRaw, &incoming)
			for key, value := range incoming {
				moveEnd[key] = value
			}
			merged["move_to"] = rawValue(moveEnd)
		} else {
			delete(merged, "move_to")
		}
		actors = append(actors, merged)
	}
	if light, set := known["light"]; set {
		previous["light"] = light
	} else {
		delete(previous, "light") // back to the default light
	}
	if preset, set := known["set_preset"]; set {
		previous["set_preset"] = preset
	} else {
		delete(previous, "set_preset") // back to the default studio cyc
	}
	if sky, set := known["sky_preset"]; set {
		previous["sky_preset"] = sky
	} else {
		delete(previous, "sky_preset") // back to matching the set preset
	}
	if spec.CameraEnd != nil {
		cameraEnd := object(previous, "camera_end")
		if cameraEnd == nil {
			cameraEnd = ProjectDocument{}
		}
		for key, value := range object(known, "camera_end") {
			cameraEnd[key] = value
		}
		previous["camera_end"] = rawValue(cameraEnd)
	} else {
		delete(previous, "camera_end")
	}
	if spec.DOF.active() {
		previous["dof"] = known["dof"]
	} else {
		delete(previous, "dof")
	}
	if spec.Shader.active() {
		shader := object(previous, "shader")
		if shader == nil {
			shader = ProjectDocument{}
		}
		shader["source"], shader["target"] = rawValue(spec.Shader.Source), rawValue(spec.Shader.Target)
		if len(spec.Shader.Textures) != 0 {
			shader["textures"] = rawValue(spec.Shader.Textures)
		} else {
			delete(shader, "textures")
		}
		previous["shader"] = rawValue(shader)
	} else if spec.Shader != nil {
		delete(previous, "shader")
	}
	previous["version"], previous["material"] = known["version"], known["material"]
	previous["actors"], previous["camera"] = rawValue(actors), rawValue(camera)
	if len(spec.Props) > 0 {
		props := []ProjectDocument{}
		for _, prop := range list(known, "props") {
			merged := ProjectDocument{}
			for _, prior := range list(previous, "props") {
				if shotText(prior, "id") == shotText(prop, "id") {
					merged = prior
					break
				}
			}
			for key, value := range prop {
				merged[key] = value
			}
			props = append(props, merged)
		}
		previous["props"] = rawValue(props)
	} else {
		delete(previous, "props")
	}
	return rawValue(previous)
}

const blockingMaxActors = 8

// blockingPalette gives each new actor a colour with its own plain name, so a
// prompt can say "the teal figure" without ambiguity.
var blockingPalette = []string{"#bd754b", "#56857c", "#4f6fa8", "#8a5a8c", "#b9a13d", "#b04a48", "#6f8f3f", "#c46a94"}

// addBlockingActor appends a standing actor with an unused identity, an unused
// colour name and a free spot on the stage.
func addBlockingActor(spec blockingScene) (blockingScene, error) {
	if len(spec.Actors) >= blockingMaxActors {
		return spec, fmt.Errorf("A blocking scene supports up to %d actors", blockingMaxActors)
	}
	ids, names := map[string]bool{}, map[string]bool{}
	for _, actor := range spec.Actors {
		ids[actor.ID], names[colourName(actor.Colour)] = true, true
	}
	actor := blockingActor{Height: 1.75, Colour: blockingPalette[len(spec.Actors)%len(blockingPalette)]}
	for letter := 'a'; letter <= 'z'; letter++ {
		if id := "actor-" + string(letter); !ids[id] {
			actor.ID, actor.Name = id, "Actor "+strings.ToUpper(string(letter))
			break
		}
	}
	for _, colour := range blockingPalette {
		if !names[colourName(colour)] {
			actor.Colour = colour
			break
		}
	}
	// Try the centre line first, then alternate outwards, nearer the camera.
	for _, spot := range [][2]float64{{0, 1}, {1.5, 1}, {-1.5, 1}, {3, 1}, {-3, 1}, {0, 2.5}, {1.5, 2.5}, {-1.5, 2.5}, {3, 2.5}, {-3, 2.5}} {
		free := true
		for _, other := range spec.Actors {
			free = free && math.Hypot(other.X-spot[0], other.Z-spot[1]) >= .75
		}
		if free {
			actor.X, actor.Z = spot[0], spot[1]
			break
		}
	}
	spec.Actors = append(append([]blockingActor{}, spec.Actors...), actor)
	return spec, nil
}

// removeBlockingActor drops the actor at index. A scene keeps at least one.
func removeBlockingActor(spec blockingScene, index int) (blockingScene, error) {
	if index < 0 || index >= len(spec.Actors) {
		return spec, fmt.Errorf("Choose an actor in this scene to remove")
	}
	if len(spec.Actors) == 1 {
		return spec, fmt.Errorf("A blocking scene keeps at least one actor")
	}
	actors := append([]blockingActor{}, spec.Actors[:index]...)
	spec.Actors = append(actors, spec.Actors[index+1:]...)
	return spec, nil
}

// colourName gives a #rrggbb colour the plain word an image model understands.
func colourName(hexColour string) string {
	if !blockingColour.MatchString(hexColour) {
		return "grey"
	}
	n, _ := strconv.ParseUint(hexColour[1:], 16, 32)
	r, g, b := float64(n>>16&255)/255, float64(n>>8&255)/255, float64(n&255)/255
	high, low := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	light, spread := (high+low)/2, high-low
	saturation := 0.0
	if spread > 0 {
		saturation = spread / (1 - math.Abs(2*light-1))
	}
	switch {
	case light < .12:
		return "black"
	case saturation < .12 && light > .85:
		return "white"
	case saturation < .12:
		return "grey"
	}
	hue := 0.0
	switch high {
	case r:
		hue = 60 * math.Mod((g-b)/spread, 6)
	case g:
		hue = 60 * ((b-r)/spread + 2)
	default:
		hue = 60 * ((r-g)/spread + 4)
	}
	if hue < 0 {
		hue += 360
	}
	switch {
	case hue < 15 || hue >= 335:
		return "red"
	case hue < 40 && light < .32:
		return "brown"
	case hue < 40:
		return "orange"
	case hue < 65:
		return "yellow"
	case hue < 155:
		return "green"
	case hue < 195:
		return "teal"
	case hue < 255:
		return "blue"
	case hue < 310:
		return "purple"
	}
	return "pink"
}

// blockingPosterState says what a shot's saved camera poster is worth. The
// poster record outlives scene edits, so "has a poster" and "the poster shows
// the saved scene" are different facts; every reader goes through here.
type blockingPosterState int

const (
	blockingPosterNone    blockingPosterState = iota // nothing captured
	blockingPosterStale                              // captured from an earlier scene or format
	blockingPosterCurrent                            // shows the saved scene in the project format
)

func blockingPoster(project, shot ProjectDocument) (ProjectDocument, blockingPosterState) {
	poster := object(shot, "blocking_poster")
	if shotText(poster, "path") == "" {
		return nil, blockingPosterNone
	}
	if len(shot["blocking_scene"]) == 0 || shotText(poster, "scene_version") != blockingVersion(shot, shotText(project, "aspect")) || number(poster, "time_seconds") > blockingDuration(shot) {
		return poster, blockingPosterStale
	}
	return poster, blockingPosterCurrent
}

// blockingStudy returns the active sketch take that was made from a poster
// with this identity, or nil.
func blockingStudy(shot ProjectDocument, job string) ProjectDocument {
	for _, asset := range list(shot, "assets") {
		if shotText(object(asset, "blocking_study"), "job_id") == job {
			return asset
		}
	}
	return nil
}

func blockingStudyJob(poster ProjectDocument) string {
	version, hash := shotText(poster, "scene_version"), shotText(poster, "sha256")
	if len(version) < 16 || len(hash) < 16 {
		return ""
	}
	job := "blocking-" + version[:16] + "-" + hash[:16]
	if len(list(poster, "texture_sources")) > 0 {
		job += "-" + strconv.FormatFloat(number(poster, "time_seconds"), 'f', -1, 64)
	}
	return job
}

// blockingLegend tells an image model how to read the shot's selected
// blocking study: which placeholder figure is which actor, and what to keep.
// It is empty unless the selected sketch came from the blocking editor, so
// prompts for every other shot stay byte-identical.
func blockingLegend(shot ProjectDocument) string {
	selected := shotText(shot, "selected_sketch")
	if selected == "" {
		return ""
	}
	for _, asset := range list(shot, "assets") {
		study := object(asset, "blocking_study")
		if shotText(asset, "id") != selected || study == nil || shotText(asset, "binned_at") != "" {
			continue
		}
		figures := []string{}
		target := shotText(study, "shader_target")
		textureGuide := ""
		if len(list(study, "texture_sources")) > 0 {
			where := map[string]string{"frame": "full frame", "floor": "stage floor", "actors": "figures"}[target]
			textureGuide = fmt.Sprintf("The captured composition at %g seconds uses storyboard imagery on the %s. Preserve the visible image detail, crop, orientation, relative scale and placement from the attached study.", number(study, "time_seconds"), where)
		}
		if target == "frame" {
			if textureGuide != "" {
				return "IMAGE STUDY: " + textureGuide
			}
			return "SHADER STUDY: Use the selected procedural artwork as the visual composition reference for this shot."
		}
		for _, actor := range list(study, "actors") {
			figure := fmt.Sprintf("the %s figure is %s", shotText(actor, "colour_name"), shotText(actor, "name"))
			if target == "actors" {
				figure = shotText(actor, "name")
			}
			if stance := shotText(actor, "stance"); stance != "" {
				figure += " (" + stance + ")"
			}
			figures = append(figures, figure)
		}
		if len(figures) == 0 {
			return ""
		}
		legend := "BLOCKING STUDY: The attached blocking study fixes the camera angle and where each figure stands and faces. " +
			"Its figures are placeholders, not character designs: " + strings.Join(figures, "; ") + ". " +
			"Replace each figure with that character and keep its position, pose, scale and facing. Do not draw the floor grid or the placeholder shapes."
		if target == "actors" && textureGuide != "" {
			legend = "BLOCKING STUDY: Keep the camera angle, pose, scale and facing of " + strings.Join(figures, ", ") + ". Use the visible imagery on each figure as its appearance reference."
		}
		if light := shotText(study, "light"); light != "" {
			legend += " " + light
		}
		if setEnv := shotText(study, "set_environment"); setEnv != "" {
			legend += " " + setEnv
		}
		if skyAtm := shotText(study, "sky_atmosphere"); skyAtm != "" {
			legend += " " + skyAtm
		}
		if camMove := shotText(study, "camera_move"); camMove != "" {
			legend += " " + camMove
		}
		if actorMove := shotText(study, "actor_move"); actorMove != "" {
			legend += " " + actorMove
		}
		if dofNote := shotText(study, "dof"); dofNote != "" {
			legend += " " + dofNote
		}
		if propDocs := list(study, "props"); len(propDocs) > 0 {
			propParts := make([]string, 0, len(propDocs))
			for _, pdoc := range propDocs {
				phrase := shotText(pdoc, "kind_phrase")
				if phrase == "" {
					phrase = blockingPropKindPhrase(shotText(pdoc, "kind"))
				}
				col := shotText(pdoc, "colour_name")
				if col == "" {
					col = colourName(shotText(pdoc, "colour"))
				}
				propParts = append(propParts, fmt.Sprintf("the %s %s is %s", col, phrase, shotText(pdoc, "name")))
			}
			legend += " Stage props in the frame: " + strings.Join(propParts, "; ") + ". Keep their placement, scale, and orientation."
		}
		if textureGuide != "" {
			legend += " " + textureGuide
		}
		return legend
	}
	return ""
}

// blockingStance says in words what a figure is doing, for the image prompt.
// A figure in every default option needs no words.
func blockingStance(actor blockingActor) string {
	words := []string{}
	for _, control := range []struct {
		options []blockingChoice
		value   string
	}{{blockingPoses, actor.Pose}, {blockingArms, actor.Arms}, {blockingLooks, actor.Look}} {
		key := blockingChoiceKey(control.options, control.value)
		for _, option := range control.options {
			if option.Key == key && option.Phrase != "" {
				words = append(words, option.Phrase)
			}
		}
	}
	return strings.Join(words, ", ")
}

// blockingLightPhrase says where the key light is, for the image prompt. The
// default light needs no words.
func blockingLightPhrase(spec blockingScene) string {
	key := blockingChoiceKey(blockingLights, spec.Light)
	for _, light := range blockingLights {
		if light.Key == key {
			return light.Phrase
		}
	}
	return ""
}
