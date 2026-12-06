package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"m31labs.dev/gosx/desktop"
)

func sceneAudioFixture(t *testing.T, store *ProjectStore) ProjectDocument {
	t.Helper()
	shots := []ProjectDocument{{"title": rawValue("Question"), "scene": rawValue("Lobby"), "dialogue": rawValue("Leaving?"), "duration": rawValue(2)}, {"title": rawValue("Listen"), "scene": rawValue("Lobby"), "duration": rawValue(2)}}
	p, err := store.CreateTemplate(ProjectDocument{"title": rawValue("Scene rehearsal"), "shots": rawValue(shots)})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSceneAudioLockExcerptAndExport(t *testing.T) {
	store := testStore(t)
	p := sceneAudioFixture(t, store)
	pid := shotText(p, "id")
	shots := list(p, "shots")
	sid := shotText(shots[0], "id")
	last := shotText(shots[1], "id")
	if !audioFirst(p) {
		t.Fatal("scripted project lost audio-first workflow")
	}
	input := fixtureWAV(5)
	for i := 2 * 8000; i < 5*8000; i++ {
		binary.LittleEndian.PutUint16(input[44+i*2:], uint16(2000))
	}
	add := func(name, source, parent string) string {
		t.Helper()
		var err error
		p, err = store.importPerformance(pid, sid, name, int64(len(input)), bytes.NewReader(input), documentRevision(p), performanceImport{source: source, parent: parent, note: "Leave the breath in."})
		if err != nil {
			t.Fatal(err)
		}
		takes := list(p, "scene_audio_takes")
		return shotText(takes[len(takes)-1], "id")
	}
	original := add("my read.wav", performanceSources[0], "")
	take := add("character.wav", performanceSources[1], original)
	if boolean(p, "music_video") || object(p, "soundtrack") != nil {
		t.Fatal("dialogue became music")
	}
	var err error
	p, err = store.lockSceneAudio(pid, sid, take, documentRevision(p))
	if err != nil {
		t.Fatal(err)
	}
	get := func() ProjectDocument {
		sh, _ := findShot(p, last)
		return lockedPerformance(p, sh, timingForScene(p, sh))
	}
	if shotText(get(), "parent") != original {
		t.Fatal("performance lineage lost")
	}
	cloud := &CloudService{store: store}
	{
		_, audio, err := cloud.sceneDialogueRef(p, shots[1], 4)
		if err != nil {
			t.Fatal(err)
		}
		if len(audio) != 44+4*16000 || binary.LittleEndian.Uint16(audio[44+2400:]) < 1000 || binary.LittleEndian.Uint16(audio[44+3*16000:]) != 0 {
			t.Fatal("wrong shot range or missing silent handle")
		}
	}
	export, err := store.ExportReview(pid)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(filepath.Join(store.path, pid, export))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	masters := 0
	for _, file := range z.File {
		if strings.HasPrefix(file.Name, "scene-audio/") {
			masters++
		}
		if file.Name == "sequence.json" {
			f, _ := file.Open()
			b, _ := io.ReadAll(f)
			f.Close()
			if !strings.Contains(string(b), `"start_seconds": 2`) {
				t.Fatal("missing editor timing")
			}
		}
	}
	if masters != 1 {
		t.Fatal("expected one master")
	}
	p, err = store.UpdateShot(pid, sid, documentRevision(p), ProjectDocument{"composition": rawValue("Wider framing")})
	if err != nil || get() == nil {
		t.Fatal("visual edit invalidated audio", err)
	}
	p, err = store.UpdateShot(pid, sid, documentRevision(p), ProjectDocument{"dialogue": rawValue("Staying?")})
	if err != nil || get() != nil {
		t.Fatal("old line kept approval", err)
	}
	if _, err = store.setSceneCuts(pid, sid, documentRevision(p), map[string]string{"end_" + sid: "3", "end_" + last: "2"}); err == nil {
		t.Fatal("accepted reversed cut")
	}
	p, err = store.setSceneCuts(pid, sid, documentRevision(p), map[string]string{"end_" + sid: "3", "end_" + last: "6"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.lockSceneAudio(pid, sid, take, documentRevision(p)); err == nil {
		t.Fatal("accepted short master")
	}
}
func TestSceneAudioBlocksVideoQuotes(t *testing.T) {
	store, cloud, _, pid, sid, aid := cloudFixture(t)
	p, err := store.UpdateProject(pid, 2, ProjectDocument{"audio_first": rawValue(true)})
	if err != nil {
		t.Fatal(err)
	}
	p, err = store.Choose(pid, sid, "keyframe", aid, true, documentRevision(p))
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{falModel, videoModels[0]} {
		_, err = cloud.Prepare(pid, sid, documentRevision(p), ProjectDocument{"kind": rawValue("video"), "model": rawValue(model), "prompt": rawValue("Cross the lobby")})
		if err == nil || !strings.Contains(err.Error(), "scene performance") {
			t.Fatal("animation must wait for audio", err)
		}
	}
	shot, _ := findShot(p, sid)
	if boolean(promptPackage(p, shot, "grok"), "animation_ready") {
		t.Fatal("manual handoff allowed unlocked motion")
	}
}

func TestSceneAudioImportGrokClip(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("requires ffmpeg")
	}
	store := testStore(t)
	p := sceneAudioFixture(t, store)
	pid := shotText(p, "id")
	sid := shotText(list(p, "shots")[0], "id")
	dir := t.TempDir()
	video := filepath.Join(dir, "performance.mp4")
	if _, err := runMedia(15*time.Second, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=s=32x32:d=1", "-f", "lavfi", "-i", "sine=frequency=330:duration=1", "-c:v", "mpeg4", "-c:a", "aac", "-shortest", video); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(video)
	if err != nil {
		t.Fatal(err)
	}
	p, err = store.importPerformance(pid, sid, "grok.mp4", int64(len(data)), bytes.NewReader(data), documentRevision(p), performanceImport{source: "Grok performance"})
	if err != nil {
		t.Fatal(err)
	}
	a := list(p, "scene_audio_takes")[0]
	f, err := store.OpenMedia(pid, shotText(a, "original_path"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	saved, _ := io.ReadAll(f)
	if !bytes.Equal(saved, data) || !strings.HasSuffix(shotText(a, "path"), ".wav") || number(a, "duration_seconds") < .99 {
		t.Fatal("original or editing audio missing")
	}
}

func TestMicrophoneTakeRetryAndSceneIdentity(t *testing.T) {
	store := testStore(t)
	p := sceneAudioFixture(t, store)
	pid, sid := shotText(p, "id"), shotText(list(p, "shots")[0], "id")
	rev := documentRevision(p)
	clip := fixtureWAV(5)
	how := performanceImport{source: "Recorded performance", captureID: "00000000-0000-4000-9000-000000000001", captureScene: "Lobby"}
	add := func() (ProjectDocument, error) {
		return store.importPerformance(pid, sid, "Delivery.wav", int64(len(clip)), bytes.NewReader(clip), rev, how)
	}
	if _, err := store.UpdateProject(pid, rev, ProjectDocument{"title": rawValue("Edit during recording")}); err != nil {
		t.Fatal(err)
	}
	p, err := add()
	if err != nil {
		t.Fatal(err)
	}
	savedRevision := documentRevision(p)
	p, err = add()
	if err != nil || documentRevision(p) != savedRevision || len(list(p, "scene_audio_takes")) != 1 {
		t.Fatal("retry duplicated or lost a recording", err)
	}
	how.captureScene = "Another scene"
	if _, err = add(); err == nil {
		t.Fatal("accepted a capture from another scene")
	}
}

func TestNativePerformanceWAVForVoiceTransfer(t *testing.T) {
	store := testStore(t)
	p := sceneAudioFixture(t, store)
	pid, sid := shotText(p, "id"), shotText(list(p, "shots")[0], "id")
	clip := fixtureWAV(5)
	p, err := store.importPerformance(pid, sid, "Quiet delivery.wav", int64(len(clip)), bytes.NewReader(clip), documentRevision(p), performanceImport{source: "Recorded performance"})
	if err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "Recording for transformation.wav")
	h := &workspaceHandler{store: store, csrf: "test", saveFile: func(opts desktop.SaveFileOptions) (string, error) {
		if opts.InitialFilename != "Quiet delivery.wav" || opts.DefaultExt != "wav" {
			t.Fatalf("wrong transfer name: %+v", opts)
		}
		return destination, nil
	}}
	values := url.Values{"csrf": {"test"}, "kind": {"performance"}, "take": {shotText(list(p, "scene_audio_takes")[0], "id")}, "project": {pid}, "revision": {"2"}}
	if res := workspacePost(h, "/download", values); res.Code != 204 {
		t.Fatalf("%d: %s", res.Code, res.Body.String())
	}
	copy, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(copy, clip) {
		t.Fatal("transferred WAV differs from the original", err)
	}
}
