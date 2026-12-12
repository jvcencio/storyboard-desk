package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var performanceSources = []string{"Recorded performance", "Transformed recording", "Text to speech", "Grok performance", "Scene mix / ambience"}

func audioFirst(p ProjectDocument) bool {
	return boolean(p, "audio_first") && !boolean(p, "music_video")
}

type sceneTiming struct {
	shots           []ProjectDocument
	start, duration float64
	basis           string
}

func sceneCue(s ProjectDocument) ProjectDocument {
	return ProjectDocument{"id": s["id"], "duration": s["duration"], "dialogue": rawOr(s, "dialogue", ""), "narration": rawOr(s, "narration", ""), "sound": rawOr(s, "sound", "")}
}

type scenePlayback struct {
	start float64
	basis string
	take  ProjectDocument
}

// Group the decoded shots once, preserving the order of return visits to a
// scene. Reuse the same cue digest and lock rules as a single-shot preview.
func playbackForShots(p ProjectDocument, shots []ProjectDocument) map[string]scenePlayback {
	if !audioFirst(p) {
		return nil
	}
	type group struct {
		cues     []ProjectDocument
		duration float64
	}
	groups := make(map[string]*group)
	out := make(map[string]scenePlayback, len(shots))
	for _, s := range shots {
		scene := shotText(s, "scene")
		g := groups[scene]
		if g == nil {
			g = &group{}
			groups[scene] = g
		}
		out[shotText(s, "id")] = scenePlayback{start: g.duration}
		g.cues = append(g.cues, sceneCue(s))
		g.duration += number(s, "duration")
	}
	takes := map[[2]string]ProjectDocument{}
	for _, take := range list(p, "scene_audio_takes") {
		k := [2]string{shotText(take, "scene"), shotText(take, "id")}
		if takes[k] == nil {
			takes[k] = take
		}
	}
	locks := object(p, "scene_audio_locks")
	for scene, g := range groups {
		basis := pythonDigest(g.cues)
		lock := object(locks, scene)
		var take ProjectDocument
		if lock != nil && shotText(lock, "basis") == basis {
			take = takes[[2]string{scene, shotText(lock, "take")}]
		}
		for _, cue := range g.cues {
			id := shotText(cue, "id")
			x := out[id]
			x.basis, x.take = basis, take
			out[id] = x
		}
	}
	return out
}

// Scene time follows storyboard order, including scenes revisited later in the edit.
func timingForScene(p, shot ProjectDocument) sceneTiming {
	var timing sceneTiming
	var cues []ProjectDocument
	for _, s := range list(p, "shots") {
		if shotText(s, "scene") != shotText(shot, "scene") {
			continue
		}
		if shotText(s, "id") == shotText(shot, "id") {
			timing.start = timing.duration
		}
		timing.shots = append(timing.shots, s)
		cues = append(cues, sceneCue(s))
		timing.duration += number(s, "duration")
	}
	timing.basis = pythonDigest(cues)
	return timing
}

func sceneTake(p ProjectDocument, scene, aid string) ProjectDocument {
	for _, take := range list(p, "scene_audio_takes") {
		if shotText(take, "scene") == scene && shotText(take, "id") == aid {
			return take
		}
	}
	return nil
}

func lockedPerformance(p, shot ProjectDocument, timing sceneTiming) ProjectDocument {
	scene := shotText(shot, "scene")
	lock := object(object(p, "scene_audio_locks"), scene)
	if lock == nil || shotText(lock, "basis") != timing.basis {
		return nil
	}
	return sceneTake(p, scene, shotText(lock, "take"))
}

func (s *ProjectStore) lockSceneAudio(pid, sid, aid string, rev int) (ProjectDocument, error) {
	return s.mutate(pid, rev, func(p ProjectDocument) error {
		shot, err := findShot(p, sid)
		if err != nil {
			return err
		}
		scene := shotText(shot, "scene")
		locks := object(p, "scene_audio_locks")
		if locks == nil {
			locks = ProjectDocument{}
		}
		if aid == "" {
			delete(locks, scene)
		} else {
			take := sceneTake(p, scene, aid)
			if take == nil {
				return fmt.Errorf("choose a take for this scene")
			}
			timing := timingForScene(p, shot)
			if number(take, "duration_seconds")+0.0000001 < timing.duration {
				return fmt.Errorf("this take is %.2f seconds short; adjust the shot durations or import a longer scene mix", timing.duration-number(take, "duration_seconds"))
			}
			locks[scene] = rawValue(ProjectDocument{"take": take["id"], "basis": rawValue(timing.basis), "at": rawValue(stamp())})
		}
		p["scene_audio_locks"] = rawValue(locks)
		return nil
	})
}

// Save all cuts together so moving a boundary cannot leave a half-updated scene.
func (s *ProjectStore) setSceneCuts(pid, sid string, rev int, ends map[string]string) (ProjectDocument, error) {
	return s.mutate(pid, rev, editSceneCuts(sid, ends))
}

func editSceneCuts(sid string, ends map[string]string) func(ProjectDocument) error {
	return func(p ProjectDocument) error {
		selected, err := findShot(p, sid)
		if err != nil {
			return err
		}
		shots, err := documentShots(p)
		if err != nil {
			return err
		}
		previous := 0.0
		for _, shot := range shots {
			if shotText(shot, "scene") != shotText(selected, "scene") {
				continue
			}
			end, err := strconv.ParseFloat(ends["end_"+shotText(shot, "id")], 64)
			duration := roundSeconds(end - previous)
			if err != nil || !finite(end) || duration < 1 || duration > 60 {
				return fmt.Errorf("each shot must cover 1–60 seconds; check the cut after %s", shotText(shot, "title"))
			}
			shot["duration"] = rawValue(duration)
			previous = roundSeconds(end)
		}
		stripDerivedShots(shots)
		p["shots"] = rawValue(shots)
		return validateCoverageReservations(p)
	}
}

type performanceImport struct {
	source, parent, note, captureID, captureScene string
	generation                                    ProjectDocument
}

var captureIDFormat = regexp.MustCompile(`^[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}$`)

func (s *ProjectStore) importPerformance(pid, sid, filename string, length int64, src io.Reader, rev int, how performanceImport) (ProjectDocument, error) {
	if !containsField(performanceSources, how.source) {
		return nil, fmt.Errorf("choose how this performance was made")
	}
	if err := validateText(rawValue(how.note)); err != nil {
		return nil, err
	}
	filename = filepath.Base(strings.ReplaceAll(filename, "\\", "/"))
	ext := strings.ToLower(filepath.Ext(filename))
	demux := map[string]string{".wav": "wav", ".mp3": "mp3", ".m4a": "mov", ".mp4": "mov", ".mov": "mov", ".webm": "matroska"}[ext]
	if demux == "" {
		return nil, fmt.Errorf("import a WAV, MP3, M4A, MP4, MOV or WebM file")
	}
	if how.captureID != "" && (!captureIDFormat.MatchString(how.captureID) || how.source != "Recorded performance") {
		return nil, fmt.Errorf("invalid microphone recording")
	}
	return s.mutateChecked(pid, nil, func(p ProjectDocument) error {
		if how.captureID == "" && rev != documentRevision(p) {
			return ErrRevision
		}
		shot, err := findShot(p, sid)
		if err != nil {
			return err
		}
		scene := shotText(shot, "scene")
		if how.generation != nil {
			if scene != shotText(how.generation, "scene") {
				return fmt.Errorf("the source shot moved scenes before audio import")
			}
			for _, take := range list(p, "scene_audio_takes") {
				if shotText(object(take, "cloud_generation"), "job_id") == shotText(how.generation, "id") {
					return errNoProjectChange
				}
			}
		}
		if how.captureID != "" {
			// Recording appends a take. Edits elsewhere should not cost the actor a delivery.
			if scene != how.captureScene {
				return fmt.Errorf("the shot has moved to another scene; download this recording and import it into the intended scene")
			}
			for _, take := range list(p, "scene_audio_takes") {
				if shotText(take, "capture_id") == how.captureID && shotText(take, "scene") == scene {
					return errNoProjectChange
				}
			}
		}
		if how.parent != "" && (how.source != "Transformed recording" || sceneTake(p, scene, how.parent) == nil) {
			return fmt.Errorf("link a transformed take to an existing performance in this scene")
		}
		if length <= 0 || length > maxUpload {
			return fmt.Errorf("use a performance file smaller than 256 MiB")
		}
		if free, err := storageFree(s.path); err != nil {
			return err
		} else if free < uint64(length)+uint64(maxUpload)+(1<<30) {
			return fmt.Errorf("keep at least 1 GiB free after audio import")
		}
		aid, err := newStorageID()
		if err != nil {
			return err
		}
		dir, err := projectDirectory(s.root, pid)
		if err != nil {
			return err
		}
		defer dir.Close()
		stem := "media/scene-audio/" + aid
		rel := stem + ext
		hash, err := copyImportedFile(dir, rel, src, length)
		if err != nil {
			return err
		}
		original := rel
		info, err := probePCM(filepath.Join(dir.Name(), rel))
		if err != nil {
			// Keep the uploaded performance and make a PCM editing copy locally.
			tmp, err := os.CreateTemp("", "sbd-performance-*.wav")
			if err != nil {
				return err
			}
			tmp.Close()
			defer os.Remove(tmp.Name())
			_, err = runMedia(2*time.Minute, "ffmpeg", "-nostdin", "-v", "error", "-y", "-protocol_whitelist", "file,pipe", "-f", demux, "-i", filepath.Join(dir.Name(), original), "-map", "0:a:0", "-vn", "-c:a", "pcm_s16le", "-ar", "48000", "-ac", "2", "-fs", fmt.Sprint(maxUpload), tmp.Name())
			if err != nil {
				dir.Remove(original)
				return fmt.Errorf("could not read an audio track; check FFmpeg or import a PCM WAV")
			}
			info, err = probePCM(tmp.Name())
			if err != nil {
				dir.Remove(original)
				return err
			}
			file, err := os.Open(tmp.Name())
			if err != nil {
				return err
			}
			defer file.Close()
			st, err := file.Stat()
			if err != nil {
				return err
			}
			if st.Size() >= maxUpload {
				dir.Remove(original)
				return fmt.Errorf("the decoded scene exceeds 256 MiB; export a shorter scene")
			}
			rel = stem + "-audio.wav"
			hash, err = copyImportedFile(dir, rel, file, st.Size())
			if err != nil {
				dir.Remove(original)
				return err
			}
		}
		info["id"], info["scene"], info["path"], info["sha256"] = rawValue(aid), rawValue(scene), rawValue(rel), rawValue(hash)
		info["original_name"], info["original_path"], info["source"], info["notes"], info["parent"], info["at"] = rawValue(filename), rawValue(original), rawValue(how.source), rawValue(how.note), rawValue(how.parent), rawValue(stamp())
		if j := how.generation; j != nil {
			provenance := ProjectDocument{"job_id": j["id"]}
			for _, k := range []string{"provider", "model", "voice", "original_id", "prompt", "remote_id", "reserved_usd", "rate", "actual_cost_usd", "usage_cost_usd"} {
				if value, ok := j[k]; ok {
					provenance[k] = value
				}
			}
			info["cloud_generation"] = rawValue(provenance)
		}
		if how.captureID != "" {
			info["capture_id"] = rawValue(how.captureID)
		}
		p["scene_audio_takes"] = rawValue(append(list(p, "scene_audio_takes"), info))
		return nil
	})
}

// Build a small timing reference. Padding belongs to the generator slot, never to the master.
func (c *CloudService) sceneDialogueRef(p, shot ProjectDocument, seconds float64) (ProjectDocument, []byte, error) {
	timing := timingForScene(p, shot)
	take := lockedPerformance(p, shot, timing)
	duration := number(shot, "duration")
	if take == nil {
		return nil, nil, fmt.Errorf("lock the scene performance first")
	}
	if seconds < duration-0.001 || seconds > 12 || seconds <= 0 {
		return nil, nil, fmt.Errorf("choose a generation slot covering this %.2f-second shot, or split the shot", duration)
	}
	f, err := c.store.OpenMedia(shotText(p, "id"), shotText(take, "path"))
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	hasher := sha256.New()
	if _, err = io.Copy(hasher, f); err != nil {
		return nil, nil, err
	}
	if fmt.Sprintf("%x", hasher.Sum(nil)) != shotText(take, "sha256") {
		return nil, nil, fmt.Errorf("scene audio changed on disk; import and lock the performance again")
	}
	b, err := pcmExcerptForSlot(f.Name(), timing.start, timing.start+duration, seconds, 15000000)
	if err != nil {
		return nil, nil, err
	}
	return ProjectDocument{"id": rawValue("dialogue"), "role": rawValue("dialogue"), "title": take["original_name"], "path": take["path"], "sha256": rawValue(fmt.Sprintf("%x", sha256.Sum256(b))), "start_seconds": rawValue(timing.start), "end_seconds": rawValue(timing.start + duration)}, b, nil
}
