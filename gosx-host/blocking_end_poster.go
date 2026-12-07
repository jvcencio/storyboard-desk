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
	"strconv"
	"strings"

	"m31labs.dev/gosx/action"
)

func blockingHasMotion(spec blockingScene) bool {
	return spec.CameraEnd != nil || blockingHasActorMove(spec)
}

// blockingEndPoster reports the state of a shot's optional end-frame camera
// poster (parallel to blockingPoster, bound to the saved scene version hash).
func blockingEndPoster(project, shot ProjectDocument) (ProjectDocument, blockingPosterState) {
	poster := object(shot, "blocking_end_poster")
	if shotText(poster, "path") == "" {
		return nil, blockingPosterNone
	}
	if len(shot["blocking_scene"]) == 0 || shotText(poster, "scene_version") != blockingVersion(shot, shotText(project, "aspect")) || number(poster, "time_seconds") > blockingDuration(shot) {
		return poster, blockingPosterStale
	}
	return poster, blockingPosterCurrent
}

func blockingEndStudyJob(poster ProjectDocument) string {
	version, hash := shotText(poster, "scene_version"), shotText(poster, "sha256")
	if len(version) < 16 || len(hash) < 16 {
		return ""
	}
	job := "blocking-end-" + version[:16] + "-" + hash[:16]
	if len(list(poster, "texture_sources")) > 0 {
		job += "-" + strconv.FormatFloat(number(poster, "time_seconds"), 'f', -1, 64)
	}
	return job
}

func (s *ProjectStore) saveBlockingEndPoster(id, sid string, revision int, base string, image []byte, atSeconds float64) (ProjectDocument, error) {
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
			if len(shot["blocking_scene"]) == 0 {
				return fmt.Errorf("Save the blocking before capturing an end-frame poster")
			}
			if !blockingHasMotion(saved) {
				return fmt.Errorf("Add a camera move or actor walk path before capturing an end-frame poster")
			}
			duration := blockingDuration(shot)
			if !finite(atSeconds) || atSeconds < 0 || atSeconds > duration {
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
			poster := object(shot, "blocking_end_poster")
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
			rel := "media/" + sid + "/blocking/end-" + base[:16] + "-" + hash[:16] + ".png"
			if err = atomicStoredBytes(dir, rel, image); err != nil {
				return err
			}
			poster["path"], poster["sha256"], poster["scene_version"] = rawValue(rel), rawValue(hash), rawValue(base)
			poster["width"], poster["height"] = rawValue(config.Width), rawValue(config.Height)
			poster["time_seconds"] = rawValue(atSeconds)
			poster["frame_role"] = rawValue("end")
			if len(sources) > 0 {
				poster["texture_sources"] = rawValue(sources)
			} else {
				delete(poster, "texture_sources")
			}
			shot["blocking_end_poster"] = rawValue(poster)
			return nil
		})
	})
}

// useBlockingEndPoster imports the shot's current end-frame camera poster as a
// sketch take without disturbing any existing approved keyframe.
func (s *ProjectStore) useBlockingEndPoster(id, sid, base string) (ProjectDocument, error) {
	project, err := s.Load(id)
	if err != nil {
		return nil, err
	}
	shot, err := findShot(project, sid)
	if err != nil {
		return nil, err
	}
	poster, state := blockingEndPoster(project, shot)
	if state != blockingPosterCurrent {
		return nil, fmt.Errorf("Capture an end-frame poster of the saved blocking first")
	}
	if blockingVersion(shot, shotText(project, "aspect")) != base {
		return nil, ErrRevision
	}
	spec, err := readBlockingScene(shot)
	if err != nil {
		return nil, err
	}
	job := blockingEndStudyJob(poster)
	if job == "" {
		return nil, fmt.Errorf("Capture the end-frame poster again")
	}
	if existing := blockingStudy(shot, job); existing != nil {
		if shotText(existing, "binned_at") != "" {
			return nil, fmt.Errorf("This end-frame poster is already a sketch take in the bin. Restore it there")
		}
		return project, nil
	}
	file, err := s.OpenMedia(id, shotText(poster, "path"))
	if err != nil {
		return nil, fmt.Errorf("The saved end-frame poster is missing. Capture it again")
	}
	data, err := io.ReadAll(io.LimitReader(file, blockingPosterLimit+1))
	file.Close()
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != shotText(poster, "sha256") {
		return nil, fmt.Errorf("The saved end-frame poster changed on disk. Capture it again")
	}
	actors := []ProjectDocument{}
	for _, actor := range spec.Actors {
		actors = append(actors, ProjectDocument{
			"id":          rawValue(actor.ID),
			"name":        rawValue(actor.Name),
			"colour":      rawValue(actor.Colour),
			"colour_name": rawValue(colourName(actor.Colour)),
			"stance":      rawValue(blockingStance(actor)),
		})
	}
	endCamera := spec.Camera
	if spec.CameraEnd != nil {
		endCamera = *spec.CameraEnd
	}
	study := ProjectDocument{
		"integration":   rawValue("blocking"),
		"frame_role":    rawValue("end"),
		"job_id":        rawValue(job),
		"scene_version": rawValue(base),
		"poster_sha256": poster["sha256"],
		"actors":        rawValue(actors),
		"camera":        rawValue(endCamera),
		"light":         rawValue(blockingLightPhrase(spec)),
		"time_seconds":  rawOr(poster, "time_seconds", blockingDuration(shot)),
	}
	if setEnv := blockingSetPhrase(spec); setEnv != "" {
		study["set_environment"] = rawValue(setEnv)
	}
	if propDocs := blockingPropStudyDocs(spec.Props); len(propDocs) > 0 {
		study["props"] = rawValue(propDocs)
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
	if spec.Shader.active() {
		study["shader_target"] = rawValue(spec.Shader.Target)
		if len(poster["texture_sources"]) != 0 {
			study["texture_sources"] = poster["texture_sources"]
		}
	}
	return s.importMedia(id, sid, "sketch", "blocking-end-study.png", int64(len(data)), bytes.NewReader(data), documentRevision(project), "End-frame blocking study", "", study)
}

func (h *workspaceHandler) useBlockingEndPosterAction(ctx *action.Context) error {
	project, err := h.store.useBlockingEndPoster(ctx.FormData["project"], ctx.FormData["shot"], ctx.FormData["blocking_base"])
	if err != nil {
		return mutationFailure("/blocking/end-sketch", ctx.FormData, err)
	}
	h.actionSaved(ctx, project, "Blocking end-frame sketch added")
	return nil
}

func (h *workspaceHandler) blockingEndPosterRequest(w http.ResponseWriter, r *http.Request, values map[string]string, shot ProjectDocument) {
	image, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(values["image"], "data:image/png;base64,"))
	if err != nil || len(image) == 0 || len(image) > blockingPosterLimit {
		http.Error(w, "The captured PNG is missing or too large", http.StatusBadRequest)
		return
	}
	revision, err := strconv.Atoi(values["revision"])
	if err != nil {
		http.Error(w, "Invalid revision", http.StatusBadRequest)
		return
	}
	atSeconds := blockingDuration(shot)
	if value := values["time_seconds"]; value != "" {
		if atSeconds, err = strconv.ParseFloat(value, 64); err != nil {
			http.Error(w, "Invalid shot time", http.StatusBadRequest)
			return
		}
	}
	project, err := h.store.saveBlockingEndPoster(values["project"], values["shot"], revision, values["blocking_base"], image, atSeconds)
	if err != nil {
		status := http.StatusBadRequest
		if err == ErrRevision {
			status = http.StatusConflict
		}
		http.Error(w, err.Error(), status)
		return
	}
	if h.onSave != nil {
		h.onSave(documentRevision(project))
	}
	shot, _ = findShot(project, values["shot"])
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"revision": documentRevision(project),
		"url":      mediaURL(values["project"], shotText(object(shot, "blocking_end_poster"), "path")),
	})
}
