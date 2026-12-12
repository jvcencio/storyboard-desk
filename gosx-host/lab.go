package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// The standalone lab build always takes this entry point, even if launched
// directly with no arguments, without consulting normal configuration.
var labBuild string

func (w workspacePage) labMode() bool { return w.store != nil && w.store.lab }

func labAction(route string) bool {
	switch route {
	case "/mcp", "/room/start", "/room/stop", "/planning-check", "/planning-send", "/passage-review", "/scene-voice-price":
		return false
	}
	for _, prefix := range []string{"/cloud-", "/fal-", "/draw"} {
		if strings.HasPrefix(route, prefix) {
			return false
		}
	}
	return true
}

func clearLabEnvironment() {
	for _, name := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "OPENROUTER_API_KEY", "FAL_KEY", "STORYBOARD_FFMPEG", "STORYBOARD_FFPROBE", "STORYBOARD_MEDIA_BACKEND"} {
		os.Unsetenv(name)
	}
}

func startLab(open bool, archive string) error {
	clearLabEnvironment()
	base, err := checkpointParent(filepath.Join(os.TempDir(), "storyboard-lab"))
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(base, "storyboard-lab-")
	if err != nil {
		return err
	}
	created, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	ctx, stop := terminalTransfer(os.Stdout)
	s, err := prepareLabContext(ctx, dir, archive)
	stop()
	if err != nil {
		if current, e := os.Lstat(dir); e == nil && os.SameFile(created, current) {
			err = errors.Join(err, os.RemoveAll(dir))
		}
		return err
	}
	return serveLab(s, open)
}

func serveLab(s *ProjectStore, open bool) error {
	defer s.Close()
	fmt.Printf("Temporary lab folder · %s\n", s.path)
	return serveWorkspace(s, 0, open, false, false, "Storyboard Lab")
}

// The destination is created exclusively beneath a new private temporary root.
// The writable lab never accepts the original directory as its data argument.
func prepareLab(parent, archive string) (*ProjectStore, error) {
	return prepareLabContext(context.Background(), parent, archive)
}
func prepareLabContext(ctx context.Context, parent, archive string) (*ProjectStore, error) {
	dir := filepath.Join(parent, "workspace")
	if archive != "" {
		if _, e := checkArchiveContext(ctx, archive, dir); e != nil {
			return nil, e
		}
	} else if e := os.Mkdir(dir, 0700); e != nil {
		return nil, e
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s, err := openLabStore(dir, archive == "")
	if err == nil && ctx.Err() != nil {
		s.Close()
		return nil, ctx.Err()
	}
	return s, err
}

func openLabStore(dir string, sample bool) (*ProjectStore, error) {
	s, err := OpenProjectStore(dir, false)
	if err != nil {
		return nil, err
	}
	s.lab = true
	s.settings = &AppSettings{DataDir: dir}
	if sample {
		if _, err = seedLab(s, true); err != nil {
			s.Close()
			return nil, err
		}
	}
	return s, nil
}

// The full sample adds references before approving starters and optional
// motion clips when FFmpeg is available. Minimal test fixtures omit both.
func seedLab(s *ProjectStore, full bool) (ProjectDocument, error) {
	if !s.lab {
		return nil, fmt.Errorf("example projects require the isolated lab")
	}
	var shots []ProjectDocument
	for i, title := range []string{"First light", "The pass", "A glint of water", "Long shadows", "At the crossing", "The far shore"} {
		scene := []string{"Ridge", "Valley", "River"}[i/2]
		shots = append(shots, ProjectDocument{"title": rawValue(title), "scene": rawValue(scene), "purpose": rawValue([]string{"Establish the route at sunrise.", "Reveal the valley below.", "Find the river through the haze.", "Hold on the changing light.", "Bring the path to the water.", "End on the distant ridgeline."}[i]), "duration": rawValue(3)})
	}
	p, err := s.CreateTemplate(ProjectDocument{"title": rawValue("Crossing at Dawn"), "aspect": rawValue("16:9"), "brief": rawValue("A wordless journey from the ridge to the river."), "shots": rawValue(shots)})
	if err != nil {
		return nil, err
	}
	id := shotText(p, "id")
	if full {
		for i, r := range []struct{ name, note string }{
			{"Ridge at sunrise", "Keep the brightest snow just under the sun."},
			{"Cool river light", "Look for a silver edge on the near bank."},
			{"Evening shadow", "Hold the last orange light above the trees."},
		} {
			data, e := labArtwork(5 + i)
			if e != nil {
				return nil, e
			}
			p, e = s.ImportMedia(id, "", "reference", fmt.Sprintf("Valley %02d.png", i+1), int64(len(data)), bytes.NewReader(data), documentRevision(p), r.name, r.note)
			if e != nil {
				return nil, e
			}
		}
	}
	for i, shot := range list(p, "shots")[:4] {
		sid := shotText(shot, "id")
		importTake := func(kind, name string, data []byte, selectIt bool) error {
			p, err = s.ImportMedia(id, sid, kind, name, int64(len(data)), bytes.NewReader(data), documentRevision(p), "", "")
			if err != nil {
				return err
			}
			if selectIt {
				a := list(list(p, "shots")[i], "assets")
				p, err = s.Choose(id, sid, kind, shotText(a[len(a)-1], "id"), kind == "keyframe" && i < 3, documentRevision(p))
			}
			return err
		}
		count := 1
		if i == 0 {
			count = 3
		}
		for j := 0; j < count; j++ {
			data, e := labArtwork(i + j*4)
			if e != nil {
				return nil, e
			}
			if e = importTake("keyframe", fmt.Sprintf("Study %02d.png", j+1), data, j == 0); e != nil {
				return nil, e
			}
		}
		if !full || i > 1 {
			continue
		}
		if _, e := exec.LookPath("ffmpeg"); e != nil {
			continue
		}
		clip, e := labMovies[i]()
		if e == nil && len(clip) > 0 {
			if e = importTake("clip", "Timing study.mp4", clip, true); e != nil {
				return nil, e
			}
		}
	}
	s.labSample = id
	return p, nil
}
