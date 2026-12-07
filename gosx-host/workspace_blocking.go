package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/action"
	"m31labs.dev/gosx/island"
	"m31labs.dev/gosx/server"
)

// A full-colour procedural frame can occupy four bytes per canvas pixel.
const blockingPosterLimit = 4 << 20

func (s *ProjectStore) saveBlocking(id, sid string, revision int, base string, spec *blockingScene, image []byte, atSeconds float64) (ProjectDocument, error) {
	var saved blockingScene
	return s.mutateChecked(id, func(project ProjectDocument) error {
		shot, err := findShot(project, sid)
		if err != nil {
			return err
		}
		if revision < 0 || revision > documentRevision(project) || blockingVersion(shot, shotText(project, "aspect")) != base {
			return ErrRevision
		}
		saved, err = readBlockingScene(shot)
		return err
	}, func(project ProjectDocument) error {
		return editShotDocument(project, sid, func(shot ProjectDocument) error {
			if spec != nil {
				if _, err := spec.Shader.textureSources(project, sid); err != nil {
					return err
				}
				shot["blocking_scene"] = mergeBlockingScene(shot["blocking_scene"], *spec)
				if blockingVersion(shot, shotText(project, "aspect")) == base {
					return errNoProjectChange
				}
				return nil
			}
			if len(shot["blocking_scene"]) == 0 {
				return fmt.Errorf("Save the blocking before capturing a poster")
			}
			if !finite(atSeconds) || atSeconds < 0 || atSeconds > blockingDuration(shot) {
				return fmt.Errorf("Choose a time within the shot duration")
			}
			sources, err := saved.Shader.textureSources(project, sid)
			if err != nil {
				return err
			}
			config, err := png.DecodeConfig(bytes.NewReader(image))
			if err != nil || config.Width < 128 || config.Height < 128 || config.Width > 1920 || config.Height > 1920 || config.Width*config.Height > 1920*1080 {
				return fmt.Errorf("The poster must be a PNG between 128 and 1920 pixels per side")
			}
			ratio := blockingAspect(shotText(project, "aspect"))
			if difference := float64(config.Width) - float64(config.Height)*ratio; difference < -3 || difference > 3 {
				return fmt.Errorf("Capture the Camera view in the project format")
			}
			frame, err := png.Decode(bytes.NewReader(image))
			if err != nil {
				return fmt.Errorf("The captured poster could not be read")
			}
			colours := map[uint32]bool{}
			for y := 0; y < config.Height; y += max(1, config.Height/40) {
				for x := 0; x < config.Width; x += max(1, config.Width/40) {
					r, g, b, a := frame.At(x, y).RGBA()
					if a > 0 {
						colours[(r>>10)<<12|(g>>10)<<6|b>>10] = true
					}
				}
			}
			solidArtwork := saved.Shader.active() && saved.Shader.Target == "frame" && len(colours) > 0
			if len(colours) < 3 && !solidArtwork {
				return fmt.Errorf("The captured frame is blank. Wait for the preview and try again")
			}
			digest := sha256.Sum256(image)
			hash := hex.EncodeToString(digest[:])
			poster := object(shot, "blocking_poster")
			if poster == nil {
				poster = ProjectDocument{}
			}
			if shotText(poster, "sha256") == hash && shotText(poster, "scene_version") == base && number(poster, "time_seconds") == atSeconds {
				return errNoProjectChange
			}
			dir, err := projectDirectory(s.root, id)
			if err != nil {
				return err
			}
			defer dir.Close()
			rel := "media/" + sid + "/blocking/" + base[:16] + "-" + hash[:16] + ".png"
			if err = atomicStoredBytes(dir, rel, image); err != nil {
				return err
			}
			poster["path"], poster["sha256"], poster["scene_version"] = rawValue(rel), rawValue(hash), rawValue(base)
			poster["width"], poster["height"] = rawValue(config.Width), rawValue(config.Height)
			if len(sources) > 0 {
				poster["texture_sources"] = rawValue(sources)
			} else {
				delete(poster, "texture_sources")
			}
			if saved.Shader.active() || saved.CameraEnd != nil || blockingHasActorMove(saved) {
				poster["time_seconds"] = rawValue(atSeconds)
			} else {
				delete(poster, "time_seconds")
			}
			shot["blocking_poster"] = rawValue(poster)
			return nil
		})
	})
}

func (h *workspaceHandler) saveBlockingAction(ctx *action.Context) error {
	spec, fields := decodeBlockingFields(ctx.FormData)
	revision, err := strconv.Atoi(ctx.FormData["revision"])
	if err != nil {
		fields["revision"] = "Reopen the shot to get a valid revision."
	}
	if len(fields) == 0 && spec.Shader.active() {
		var images storyboardImages
		if len(spec.Shader.Textures) > 0 {
			project, err := h.store.Load(ctx.FormData["project"])
			if err != nil {
				return mutationFailure("/blocking/save", ctx.FormData, err)
			}
			images = projectImages(project, ctx.FormData["shot"])
		}
		if _, err := spec.Shader.compile(images); err != nil {
			fields["shader_source"] = err.Error()
		}
	}
	if len(fields) > 0 {
		return validationFailure(ctx.FormData, fields, "Check the blocking fields")
	}
	message := "Blocking saved"
	if op := ctx.FormData["op"]; op != "" {
		// "Add actor" and "Remove" are submit buttons of this form, so the
		// edits already typed in the other fields are saved with them.
		if spec, message, err = applyBlockingOp(spec, op); err != nil {
			return mutationFailure("/blocking/save", ctx.FormData, err)
		}
	}
	project, err := h.store.saveBlocking(ctx.FormData["project"], ctx.FormData["shot"], revision, ctx.FormData["blocking_base"], &spec, nil, 0)
	if err != nil {
		return mutationFailure("/blocking/save", ctx.FormData, err)
	}
	h.actionSaved(ctx, project, message)
	return nil
}

func applyBlockingOp(spec blockingScene, op string) (blockingScene, string, error) {
	if op == "add-actor" {
		spec, err := addBlockingActor(spec)
		return spec, "Actor added", err
	}
	if index, ok := strings.CutPrefix(op, "remove-actor."); ok {
		n, err := strconv.Atoi(index)
		if err != nil {
			return spec, "", fmt.Errorf("Choose an actor in this scene to remove")
		}
		spec, err := removeBlockingActor(spec, n)
		return spec, "Actor removed", err
	}
	if op == "add-prop" {
		spec, err := addBlockingProp(spec, "table")
		return spec, "Stage prop added", err
	}
	if kind, ok := strings.CutPrefix(op, "add-prop."); ok {
		spec, err := addBlockingProp(spec, kind)
		return spec, "Stage prop added", err
	}
	if index, ok := strings.CutPrefix(op, "remove-prop."); ok {
		n, err := strconv.Atoi(index)
		if err != nil {
			return spec, "", fmt.Errorf("Choose a stage prop in this scene to remove")
		}
		spec, err := removeBlockingProp(spec, n)
		return spec, "Stage prop removed", err
	}
	return spec, "", fmt.Errorf("Unknown blocking action")
}

// useBlockingPoster adds the current camera poster to the shot as a sketch
// take, which makes it selectable as an image reference for generation. The
// take records the scene it shows and its actor legend, so the prompt can
// explain the figures even after the scene changes.
func (s *ProjectStore) useBlockingPoster(id, sid, base string) (ProjectDocument, error) {
	project, err := s.Load(id)
	if err != nil {
		return nil, err
	}
	shot, err := findShot(project, sid)
	if err != nil {
		return nil, err
	}
	poster, state := blockingPoster(project, shot)
	if state != blockingPosterCurrent {
		return nil, fmt.Errorf("Capture a camera poster of the saved blocking first")
	}
	if blockingVersion(shot, shotText(project, "aspect")) != base {
		return nil, ErrRevision
	}
	spec, err := readBlockingScene(shot)
	if err != nil {
		return nil, err
	}
	job := blockingStudyJob(poster)
	if job == "" {
		return nil, fmt.Errorf("Capture the camera poster again")
	}
	if existing := blockingStudy(shot, job); existing != nil {
		if shotText(existing, "binned_at") != "" {
			return nil, fmt.Errorf("This poster is already a sketch take in the bin. Restore it there")
		}
		return project, nil
	}
	file, err := s.OpenMedia(id, shotText(poster, "path"))
	if err != nil {
		return nil, fmt.Errorf("The saved poster is missing. Capture it again")
	}
	data, err := io.ReadAll(io.LimitReader(file, blockingPosterLimit+1))
	file.Close()
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != shotText(poster, "sha256") {
		return nil, fmt.Errorf("The saved poster changed on disk. Capture it again")
	}
	actors := []ProjectDocument{}
	for _, actor := range spec.Actors {
		actors = append(actors, ProjectDocument{"id": rawValue(actor.ID), "name": rawValue(actor.Name), "colour": rawValue(actor.Colour),
			"colour_name": rawValue(colourName(actor.Colour)), "stance": rawValue(blockingStance(actor))})
	}
	study := ProjectDocument{"integration": rawValue("blocking"), "job_id": rawValue(job), "scene_version": rawValue(base),
		"poster_sha256": poster["sha256"], "actors": rawValue(actors), "camera": rawValue(spec.Camera), "light": rawValue(blockingLightPhrase(spec))}
	if setEnv := blockingSetPhrase(spec); setEnv != "" {
		study["set_environment"] = rawValue(setEnv)
	}
	if skyAtm := blockingSkyPhrase(spec); skyAtm != "" {
		study["sky_atmosphere"] = rawValue(skyAtm)
	}
	if camMove := blockingCameraMovePhrase(spec); camMove != "" {
		study["camera_move"] = rawValue(camMove)
	}
	if actorMove := blockingActorMovePhrase(spec); actorMove != "" {
		study["actor_move"] = rawValue(actorMove)
	}
	if dofNote := blockingDOFPhrase(spec); dofNote != "" {
		study["dof"] = rawValue(dofNote)
	}
	if propDocs := blockingPropStudyDocs(spec.Props); len(propDocs) > 0 {
		study["props"] = rawValue(propDocs)
	}
	if spec.Shader.active() {
		study["shader_target"] = rawValue(spec.Shader.Target)
		study["time_seconds"] = rawOr(poster, "time_seconds", 0)
		if len(poster["texture_sources"]) != 0 {
			study["texture_sources"] = poster["texture_sources"]
		}
	}
	// importMedia rejects a project that changed since Load, so the poster
	// checked above is the one that becomes the take.
	return s.importMedia(id, sid, "sketch", "blocking-study.png", int64(len(data)), bytes.NewReader(data), documentRevision(project), "", "", study)
}

func (h *workspaceHandler) useBlockingPosterAction(ctx *action.Context) error {
	project, err := h.store.useBlockingPoster(ctx.FormData["project"], ctx.FormData["shot"], ctx.FormData["blocking_base"])
	if err != nil {
		return mutationFailure("/blocking/sketch", ctx.FormData, err)
	}
	h.actionSaved(ctx, project, "Blocking sketch added")
	return nil
}

func (h *workspaceHandler) blockingRequest(w http.ResponseWriter, r *http.Request) {
	values := formValues(r.PostForm)
	project, err := h.store.Load(values["project"])
	if err != nil {
		http.Error(w, "Project unavailable", 404)
		return
	}
	shot, err := findShot(project, values["shot"])
	if err != nil {
		http.Error(w, "Shot unavailable", 404)
		return
	}
	if _, err = readBlockingScene(shot); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if r.URL.Path == "/blocking/frame" {
		spec, fields := decodeBlockingFields(values)
		if len(fields) != 0 {
			http.Error(w, "Check the actor and camera fields before framing.", http.StatusUnprocessableEntity)
			return
		}
		camera, err := frameBlockingActors(spec, shotText(project, "aspect"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(camera)
		return
	}
	if r.URL.Path == "/blocking/preview" {
		spec, fields := decodeBlockingFields(values)
		prior, err := url.ParseQuery(values["previous"])
		before, previousFields := decodeBlockingFields(formValues(prior))
		if len(fields) > 0 || err != nil || len(previousFields) > 0 {
			if message := fields["shader_source"]; message != "" {
				http.Error(w, message, http.StatusUnprocessableEntity)
				return
			}
			http.Error(w, "Check the blocking fields", 400)
			return
		}
		var images storyboardImages
		if (spec.Shader != nil && len(spec.Shader.Textures) != 0) || (before.Shader != nil && len(before.Shader.Textures) != 0) {
			images = projectImages(project, values["shot"])
		}
		// A previously displayed take may have been binned in another tab.
		// Its old material is only used on the left side of the scene diff.
		priorImages := images
		if before.Shader != nil {
			for _, key := range before.Shader.Textures {
				if _, ok := images.lookup(key); !ok {
					priorImages = append(priorImages, storyboardImage{Key: key})
				}
			}
		}
		previous, err := blockingRender(before, shotText(project, "aspect"), prior.Get("mode"), priorImages)
		if err != nil {
			http.Error(w, "Material unavailable", 500)
			return
		}
		next, err := blockingRender(spec, shotText(project, "aspect"), values["mode"], images)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		// A pose change only moves meshes. Sending transforms instead of whole
		// records keeps the two shader sources out of every drag update.
		commands := blockingPreviewCommands(previous, next)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"commands": commands})
		return
	}
	if r.URL.Path == "/blocking/end-poster" {
		h.blockingEndPosterRequest(w, r, values, shot)
		return
	}
	if r.URL.Path != "/blocking/poster" {
		http.NotFound(w, r)
		return
	}
	image, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(values["image"], "data:image/png;base64,"))
	if err != nil || len(image) == 0 || len(image) > blockingPosterLimit {
		http.Error(w, "The captured PNG is missing or too large", 400)
		return
	}
	revision, err := strconv.Atoi(values["revision"])
	if err != nil {
		http.Error(w, "Invalid revision", 400)
		return
	}
	var atSeconds float64
	if value := values["time_seconds"]; value != "" {
		if atSeconds, err = strconv.ParseFloat(value, 64); err != nil {
			http.Error(w, "Invalid shot time", http.StatusBadRequest)
			return
		}
	}
	project, err = h.store.saveBlocking(values["project"], values["shot"], revision, values["blocking_base"], nil, image, atSeconds)
	if err != nil {
		status := 400
		if err == ErrRevision {
			status = 409
		}
		http.Error(w, err.Error(), status)
		return
	}
	if h.onSave != nil {
		h.onSave(documentRevision(project))
	}
	shot, _ = findShot(project, values["shot"])
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"revision": documentRevision(project), "url": mediaURL(values["project"], shotText(object(shot, "blocking_poster"), "path"))})
}

func (w workspacePage) blockingEditor(renderer *island.Renderer) gosx.Node {
	if w.shot == nil {
		return cls("section", "paper", txt("Choose a shot to stage."))
	}
	spec, err := readBlockingScene(w.shot)
	if err != nil {
		return cls("section", "paper", el("h2", txt("Shot blocking")), el("p", attrs("role", "alert"), txt(err.Error())), link("Back to storyboard", w.href("board", shotText(w.shot, "id")), "button secondary"))
	}
	props, err := blockingRender(spec, shotText(w.project, "aspect"), "plan", nil)
	if err != nil {
		return cls("section", "paper", txt("The blocking materials could not be prepared."))
	}
	config := props.EngineConfig()
	var initial ProjectDocument
	_ = json.Unmarshal(config.Props, &initial)
	initial["camera"] = rawValue(blockingCameraPayload(props))
	config.Props = rawValue(initial)
	config.MountAttrs["class"] = "blocking-surface"
	stage := renderer.RenderEngine(config, el("p", txt("Preparing the blocking preview…")))
	form := w.form("/blocking/save")
	fields := blockingFields(spec)
	controls := append(form.controls(),
		hidden("blocking_base", form.value("blocking_base", blockingVersion(w.shot, shotText(w.project, "aspect")))),
		hidden("actor_count", form.value("actor_count", fields["actor_count"])),
		hidden("prop_count", form.value("prop_count", fields["prop_count"])),
		button("Save blocking"))
	controls = append(controls, shaderEditor(form, fields, projectImages(w.project, shotText(w.shot, "id"))))
	actors := []any{}
	selection := []any{el("legend", txt("Place on stage"))}
	for i, actor := range spec.Actors {
		prefix := fmt.Sprintf("actor.%d.", i)
		selected := attrs()
		if i == 0 {
			selected = attrs("checked", "checked")
		}
		selection = append(selection, cls("label", "blocking-actor-select", el("input", attrs("type", "radio", "name", "selected_actor", "value", strconv.Itoa(i)), selected), txt(actor.Name)))
		items := []any{hidden(prefix+"id", actor.ID)}
		for _, field := range [][3]string{{"name", "Name", "text"}, {"x", "Across · m", "number"}, {"z", "Depth · m", "number"}, {"heading", "Facing · °", "number"}, {"height", "Height · m", "number"}, {"colour", "Colour", "color"}} {
			items = append(items, blockingField(form, field[1], prefix+field[0], fields[prefix+field[0]], field[2]))
		}
		items = append(items,
			blockingSelect(form, "Pose", prefix+"pose", fields[prefix+"pose"], blockingPoses),
			blockingSelect(form, "Arms", prefix+"arms", fields[prefix+"arms"], blockingArms),
			blockingSelect(form, "Looking", prefix+"look", fields[prefix+"look"], blockingLooks),
			actorMoveEditor(form, fields, i, actor))
		if len(spec.Actors) > 1 {
			items = append(items, el("button", attrs("type", "submit", "name", "op", "value", fmt.Sprintf("remove-actor.%d", i), "class", "button secondary blocking-remove", "aria-label", "Remove "+actor.Name), txt("Remove")))
		}
		actors = append(actors, cls("fieldset", "blocking-actor", el("legend", txt(actor.Name)), fragment(items...)))
	}
	if len(spec.Actors) < blockingMaxActors {
		actors = append(actors, cls("p", "blocking-add", el("button", attrs("type", "submit", "name", "op", "value", "add-actor", "class", "button secondary"), txt("Add actor"))))
	}
	for i, prop := range spec.Props {
		selection = append(selection, cls("label", "blocking-actor-select blocking-prop-select",
			el("input", attrs("type", "radio", "name", "selected_actor", "value", fmt.Sprintf("prop.%d", i))),
			txt(prop.Name+" ("+blockingPropKindLabel(prop.Kind)+")")))
	}
	camera := []any{el("legend", txt("Camera · 36 mm sensor"))}
	for _, field := range [][2]string{{"x", "Across · m"}, {"y", "Height · m"}, {"z", "Distance · m"}, {"pan", "Pan · °"}, {"tilt", "Tilt · °"}, {"lens", "Lens · mm"}} {
		camera = append(camera, blockingField(form, field[1], "camera."+field[0], fields["camera."+field[0]], "number"))
	}
	camera = append(camera, blockingSelect(form, "Key light", "light", fields["light"], blockingLights))
	camera = append(camera, blockingSelect(form, "Set preset", "set_preset", fields["set_preset"], blockingSetPresets))
	camera = append(camera, blockingSelect(form, "Sky atmosphere", "sky_preset", fields["sky_preset"], blockingSkyPresets))
	controls = append(controls, fragment(actors...), stagePropsEditor(form, fields, spec.Props), cls("fieldset", "blocking-camera", fragment(camera...)),
		cameraMoveEditor(form, fields), dofEditor(form, fields))
	sketch := w.form("/blocking/sketch")
	endSketch := w.form("/blocking/end-sketch")
	var posterNode, noteNode, offerNode gosx.Node
	poster, posterState := blockingPoster(w.project, w.shot)
	seconds := blockingDuration(w.shot)
	atSeconds := 0.0
	offered := false
	if posterState == blockingPosterCurrent {
		atSeconds = min(seconds, max(0, number(poster, "time_seconds")))
		posterNode = el("img", attrs("src", mediaURL(shotText(w.project, "id"), shotText(poster, "path")), "alt", "Saved camera blocking study", "class", "blocking-poster"))
		if study := blockingStudy(w.shot, blockingStudyJob(poster)); study != nil && shotText(study, "binned_at") == "" {
			note := fmt.Sprintf("This poster is sketch take %g. ", number(study, "take"))
			if shotText(w.shot, "selected_sketch") == shotText(study, "id") {
				note += "It is the shot's selected composition sketch."
			} else {
				note += "It is not selected. Select it among the shot's takes to add the figure legend to the image prompt."
			}
			noteNode = el("p", attrs("class", "fine blocking-study", "data-blocking-study-note", "true"), txt(note))
		} else {
			offered = true
		}
	}
	if len(w.shot["blocking_scene"]) > 0 {
		// The offer is in the page whenever a poster can exist, so the client
		// can reveal it after a capture without a reload.
		offer := attrs("class", "blocking-study", "data-blocking-study-offer", "true")
		if !offered {
			offer = append(offer, attrs("hidden", "hidden")...)
		}
		offerNode = el("div", offer, el("form", append(sketch.controls(),
			hidden("blocking_base", blockingVersion(w.shot, shotText(w.project, "aspect"))),
			el("button", attrs("type", "submit", "class", "button secondary"), txt("Use poster as composition sketch")),
			el("p", attrs("class", "fine"), txt("Adds the poster as a sketch take that image generation can use as a layout reference.")))...))
	}
	var endPosterNode, endNoteNode, endOfferNode gosx.Node
	endPoster, endPosterState := blockingEndPoster(w.project, w.shot)
	endOffered := false
	if endPosterState == blockingPosterCurrent {
		endPosterNode = el("img", attrs("src", mediaURL(shotText(w.project, "id"), shotText(endPoster, "path")), "alt", "Saved end-frame camera blocking study", "class", "blocking-poster", "data-blocking-end-poster", "true"))
		if study := blockingStudy(w.shot, blockingEndStudyJob(endPoster)); study != nil && shotText(study, "binned_at") == "" {
			note := fmt.Sprintf("This end-frame poster is sketch take %g. Choose it as an End frame in Generate for video transitions.", number(study, "take"))
			endNoteNode = el("p", attrs("class", "fine blocking-study", "data-blocking-end-study-note", "true"), txt(note))
		} else {
			endOffered = true
		}
	}
	if len(w.shot["blocking_scene"]) > 0 {
		endOffer := attrs("class", "blocking-study", "data-blocking-end-study-offer", "true")
		if !endOffered {
			endOffer = append(endOffer, attrs("hidden", "hidden")...)
		}
		endOfferNode = el("div", endOffer, el("form", append(endSketch.controls(),
			hidden("blocking_base", blockingVersion(w.shot, shotText(w.project, "aspect"))),
			el("button", attrs("type", "submit", "class", "button secondary"), txt("Use end poster as composition sketch")),
			el("p", attrs("class", "fine"), txt("Adds the end-frame poster as a sketch take that video generation can use as an end frame.")))...))
	}
	var failure gosx.Node
	for _, rejected := range []*action.Result{form.Rejected, sketch.Rejected, endSketch.Rejected} {
		if rejected != nil {
			failure = el("p", attrs("role", "alert", "class", "error"), txt(rejected.Message))
		}
	}
	var initialFields gosx.AttrList
	if form.Rejected != nil {
		// The canvas mounts the saved Plan, even when the form reopens a
		// rejected draft. Diff the first correction against that canvas.
		saved := url.Values{"mode": {"plan"}}
		for name, value := range fields {
			saved.Set(name, value)
		}
		initialFields = attrs("data-blocking-initial", saved.Encode())
	}
	dataTexAttr := attrs()
	if manifest, err := editorManifest(); err == nil && manifest.Runtime.BootstrapFeatureScene3DDataTexture.File != "" {
		dataTexAttr = attrs("data-scene3d-data-texture-url", "/client/assets/runtime/"+manifest.Runtime.BootstrapFeatureScene3DDataTexture.File)
	}
	hasSoundtrack := object(w.project, "soundtrack") != nil && shotText(object(w.project, "soundtrack"), "path") != ""
	endCaptureAttrs := attrs("type", "button", "data-blocking-capture-end", "true")
	if !blockingHasMotion(spec) {
		endCaptureAttrs = append(endCaptureAttrs, attrs("hidden", "hidden")...)
	}
	editor := cls("section", "blocking-editor", attrs("data-blocking-editor", "true", "data-mode", "plan", "data-aspect", shotText(w.project, "aspect"), "data-saved", strconv.FormatBool(len(w.shot["blocking_scene"]) > 0), "data-has-camera-move", strconv.FormatBool(spec.CameraEnd != nil), "data-has-actor-move", strconv.FormatBool(blockingHasActorMove(spec)), "data-project-id", shotText(w.project, "id"), "data-has-soundtrack", strconv.FormatBool(hasSoundtrack)), dataTexAttr, initialFields,
		failure,
		cls("header", "blocking-heading", el("div", cls("p", "eyebrow", txt("SHOT BLOCKING")), el("h2", txt(shotText(w.shot, "title")))), link("Back to storyboard", w.href("board", shotText(w.shot, "id")), "button secondary")),
		cls("div", "blocking-layout", el("div", cls("div", "blocking-toolbar", el("div", attrs("role", "group", "aria-label", "Stage view"), el("button", attrs("type", "button", "data-blocking-view", "plan", "aria-pressed", "true"), txt("Plan")), el("button", attrs("type", "button", "data-blocking-view", "camera", "aria-pressed", "false"), txt("Camera"))),
			el("button", attrs("type", "button", "data-blocking-frame", "true"), txt("Frame actors")),
			el("button", attrs("type", "button", "data-blocking-capture", "true"), txt("Capture camera poster")),
			el("button", endCaptureAttrs, txt("Capture end-frame poster"))),
			el("output", attrs("id", "blocking-frame-feedback")),
			cls("div", "blocking-viewport", stage), blockingMotionControls(seconds, atSeconds), el("p", attrs("class", "fine", "id", "blocking-help"), txt("Select an actor, then click or drag in Plan to place them. Positions are in metres.")),
			el("p", attrs("role", "status", "id", "blocking-status"), txt("Preparing preview…")), posterNode, noteNode, offerNode, endPosterNode, endNoteNode, endOfferNode), cls("aside", "paper blocking-inspector", el("fieldset", selection...), el("form", controls...))))
	_ = renderer.RequireFeature("motion-transport")
	_ = renderer.RequireFeature("scene3d-ribbon")
	program, err := blockingMotionProgram(seconds, spec, shotText(w.project, "aspect"))
	if err != nil {
		program, _ = blockingMotionProgram(seconds, blockingScene{}, shotText(w.project, "aspect"))
	}
	return server.MotionScope(program, editor)
}

func blockingSelect(form FormView, label, name, value string, options []blockingChoice) gosx.Node {
	current := form.value(name, value)
	nodes := []any{attrs("name", name), form.validationAttrs(name)}
	for _, option := range options {
		choice := attrs("value", option.Key)
		if option.Key == current {
			choice = append(choice, attrs("selected", "selected")...)
		}
		nodes = append(nodes, el("option", choice, txt(option.Label)))
	}
	return form.label(label, name, el("select", nodes...))
}

func blockingField(form FormView, label, name, value, kind string) gosx.Node {
	if kind != "number" {
		return form.field(label, name, value, kind)
	}
	return form.label(label, name, el("input", attrs("type", "number", "name", name, "value", form.value(name, value), "step", "any"), form.validationAttrs(name)))
}
