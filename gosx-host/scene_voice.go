package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const falVoiceChange = "fal-ai/elevenlabs/voice-changer"
const falVoiceTTS = "fal-ai/elevenlabs/tts/eleven-v3"

func voiceModel(model string) bool { return model == falVoiceChange || model == falVoiceTTS }

func voiceLabel(model string) string {
	if model == falVoiceChange {
		return "Transformed recording"
	}
	return "Emotive TTS"
}

func sceneScript(timing sceneTiming) string {
	var lines []string
	for _, s := range timing.shots {
		for _, field := range []string{"dialogue", "narration"} {
			if line := strings.TrimSpace(shotText(s, field)); line != "" {
				lines = append(lines, line)
			}
		}
	}
	return strings.Join(lines, "\n")
}

// A quote only reads price metadata. Selected media stays local until confirmation.
func (c *CloudService) voiceRate(model string) (ProjectDocument, error) {
	r, err := c.providerFor(model).Call("pricing", nil, true)
	if err != nil {
		return nil, err
	}
	for _, price := range list(r, "prices") {
		if shotText(price, "endpoint_id") != model || shotText(price, "currency") != "USD" {
			continue
		}
		unit := strings.ToLower(shotText(price, "unit"))
		valid := model == falVoiceChange && (unit == "minute" || unit == "minutes") || model == falVoiceTTS && (unit == "1000 characters" || unit == "1000 character")
		if valid && finite(number(price, "unit_price")) && number(price, "unit_price") > 0 {
			return ProjectDocument{"unit": rawValue(unit), "unit_price": price["unit_price"]}, nil
		}
	}
	return nil, fmt.Errorf("fal did not return a supported USD rate for %s", voiceLabel(model))
}

// Reserve each started minute for Voice Changer. Gate B14's 6.20-second
// recording returned one billable minute. Eleven v3 uses fractional thousands.
func voiceUnits(q ProjectDocument) float64 {
	if shotText(q, "model") == falVoiceChange {
		return math.Ceil(number(q, "duration") / 60)
	}
	return float64(utf8.RuneCountInString(shotText(q, "prompt"))) / 1000
}

func voiceReservation(q ProjectDocument) float64 {
	micros := voiceUnits(q) * number(object(q, "rate"), "unit_price") * 1e6
	return math.Ceil(math.Nextafter(micros, 0)) / 1e6
}

func (c *CloudService) prepareVoices(pid, sid string, rev int, originalID, voice, script string) ([]ProjectDocument, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, err := c.store.Load(pid)
	if err != nil {
		return nil, err
	}
	if documentRevision(p) != rev {
		return nil, ErrRevision
	}
	shot, err := findShot(p, sid)
	if err != nil {
		return nil, err
	}
	scene := shotText(shot, "scene")
	timing := timingForScene(p, shot)
	voice, script = strings.TrimSpace(voice), strings.TrimSpace(script)
	if voice == "" || utf8.RuneCountInString(voice) > 128 {
		return nil, fmt.Errorf("enter a target voice name or ID of up to 128 characters")
	}
	if utf8.RuneCountInString(script) > 5000 {
		return nil, fmt.Errorf("Eleven v3 accepts up to 5,000 characters per read")
	}
	if originalID == "" && script == "" {
		return nil, fmt.Errorf("choose a recorded take or enter the lines to read")
	}
	var quotes []ProjectDocument
	for _, model := range []string{falVoiceChange, falVoiceTTS} {
		if model == falVoiceChange && originalID == "" || model == falVoiceTTS && script == "" {
			continue
		}
		qid, err := newStorageID()
		if err != nil {
			return nil, err
		}
		q := ProjectDocument{"id": rawValue(qid), "project_id": rawValue(pid), "shot_id": rawValue(sid), "scene": rawValue(scene), "basis": rawValue(timing.basis), "kind": rawValue("voice"), "model": rawValue(model), "provider": rawValue("fal"), "voice": rawValue(voice), "original_id": rawValue(originalID), "created_at": rawValue(stamp())}
		if model == falVoiceChange {
			take := sceneTake(p, scene, originalID)
			if take == nil || shotText(take, "source") != "Recorded performance" {
				return nil, fmt.Errorf("choose an original recording from this scene")
			}
			seconds := number(take, "duration_seconds")
			if !finite(seconds) || seconds <= 0 || seconds > 300 {
				return nil, fmt.Errorf("voice transformation accepts recordings up to five minutes; choose a shorter take or select script only")
			}
			q["duration"], q["original_name"] = take["duration_seconds"], take["original_name"]
			q["refs"] = rawValue([]ProjectDocument{{"id": take["id"], "path": take["path"], "sha256": take["sha256"], "role": rawValue("dialogue")}})
		} else {
			q["prompt"] = rawValue(script)
		}
		rate, err := c.voiceRate(model)
		if err != nil {
			return nil, err
		}
		q["rate"] = rawValue(rate)
		q["reserved_usd"] = rawValue(voiceReservation(q))
		quotes = append(quotes, q)
	}
	if len(quotes) == 2 {
		quotes[0]["paired_quote"] = quotes[1]["id"]
		quotes[1]["paired_quote"] = quotes[0]["id"]
	}
	for _, q := range quotes {
		if err = c.store.writeAuxJSON("", "cloud/quotes/"+shotText(q, "id")+".json", q); err != nil {
			return nil, err
		}
	}
	return quotes, nil
}

func (c *CloudService) checkVoiceQuote(q, p, shot ProjectDocument) error {
	if shotText(shot, "scene") != shotText(q, "scene") || timingForScene(p, shot).basis != shotText(q, "basis") {
		return fmt.Errorf("the scene script or timing changed; price the reads again")
	}
	if shotText(q, "model") == falVoiceChange {
		take := sceneTake(p, shotText(shot, "scene"), shotText(q, "original_id"))
		if take == nil || number(take, "duration_seconds") != number(q, "duration") {
			return fmt.Errorf("the original recording changed. Get fresh fal estimates")
		}
	}
	if number(q, "reserved_usd") != voiceReservation(q) {
		return fmt.Errorf("the saved estimate uses an earlier billing calculation. Get fresh fal estimates")
	}
	rate, err := c.voiceRate(shotText(q, "model"))
	if err != nil {
		return err
	}
	if pythonDigest(rate) != pythonDigest(object(q, "rate")) {
		return fmt.Errorf("fal changed the rate; price the reads again")
	}
	return nil
}

func (c *CloudService) voiceInput(p, shot ProjectDocument, originalID string) (ProjectDocument, []byte, error) {
	take := sceneTake(p, shotText(shot, "scene"), originalID)
	if take == nil || shotText(take, "source") != "Recorded performance" {
		return nil, nil, fmt.Errorf("the original performance is unavailable")
	}
	f, err := c.store.OpenMedia(shotText(p, "id"), shotText(take, "path"))
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxUpload+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(b)) > maxUpload || fmt.Sprintf("%x", sha256.Sum256(b)) != shotText(take, "sha256") {
		return nil, nil, fmt.Errorf("the recording changed; import it and price again")
	}
	return take, b, nil
}

// Prefer the original PCM. A compact transfer copy keeps longer scenes within
// inline request sizes while the lossless source stays in the local project.
func (c *CloudService) voiceTransfer(snapshot string) ([]byte, error) {
	return runMedia(2*time.Minute, "ffmpeg", "-nostdin", "-v", "error", "-protocol_whitelist", "file,pipe", "-f", "wav", "-i", filepath.Join(c.store.path, "cloud", snapshot), "-vn", "-ac", "1", "-c:a", "libmp3lame", "-b:a", "192k", "-f", "mp3", "pipe:1")
}

func (c *CloudService) importVoiceResult(j, p, shot ProjectDocument, data []byte, ext string) error {
	scene := shotText(j, "scene")
	if shotText(shot, "scene") != scene {
		return fmt.Errorf("the source shot has moved scenes; the generated audio is saved with the job")
	}
	jid := shotText(j, "id")
	how := performanceImport{source: "Text to speech", generation: j}
	if shotText(j, "model") == falVoiceChange {
		how.source = "Transformed recording"
		how.parent = shotText(j, "original_id")
	}
	name := fmt.Sprintf("%s · %s · %s%s", shotText(j, "voice"), voiceLabel(shotText(j, "model")), jid[:6], ext)
	p, err := c.store.importPerformance(shotText(p, "id"), shotText(shot, "id"), name, int64(len(data)), bytes.NewReader(data), documentRevision(p), how)
	if err != nil {
		return err
	}
	for _, take := range list(p, "scene_audio_takes") {
		if shotText(object(take, "cloud_generation"), "job_id") == jid {
			return c.update(j, ProjectDocument{"status": rawValue("done"), "asset_id": take["id"], "ended_at": rawValue(stamp()), "message": rawValue("Ready to audition in Scene audio.")})
		}
	}
	return fmt.Errorf("could not verify the imported voice take")
}
