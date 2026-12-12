package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The standalone lab build always takes this entry point, even if launched
// directly with no arguments, without consulting normal configuration.
var labBuild string

func (w workspacePage) labMode() bool { return w.store != nil && w.store.lab }

func labAction(route string) bool {
	switch route {
	case "/planning-check", "/planning-send", "/passage-review", "/scene-voice-price":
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
	s, err := prepareLab(dir, archive)
	if err != nil {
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
	dir := filepath.Join(parent, "workspace")
	if archive != "" {
		if _, e := checkArchive(archive, dir); e != nil {
			return nil, e
		}
	} else if e := os.Mkdir(dir, 0700); e != nil {
		return nil, e
	}
	return openLabStore(dir, archive == "")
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

// Use local sample artwork so trying approvals and comparisons never needs
// access to an existing project or a provider account.
func labArtwork(variant int) ([]byte, error) {
	frame := image.NewRGBA(image.Rect(0, 0, 480, 270))
	palettes := [][5]color.RGBA{
		{{38, 63, 82, 255}, {249, 181, 125, 255}, {212, 137, 97, 255}, {104, 97, 98, 255}, {31, 58, 66, 255}},
		{{75, 91, 135, 255}, {252, 199, 160, 255}, {160, 120, 133, 255}, {81, 83, 120, 255}, {34, 48, 76, 255}},
		{{52, 104, 105, 255}, {252, 225, 158, 255}, {154, 166, 127, 255}, {79, 123, 112, 255}, {24, 65, 69, 255}},
	}
	p := palettes[variant%len(palettes)]
	for x := 0; x < 480; x++ {
		u := float64(x + variant*36)
		for y := 0; y < 270; y++ {
			mix := func(a, b uint8) uint8 { return uint8((int(a)*(270-y) + int(b)*y) / 270) }
			c := color.RGBA{mix(p[0].R, p[1].R), mix(p[0].G, p[1].G), mix(p[0].B, p[1].B), 255}
			if dx, dy := x-345+variant%4*65, y-96; dx*dx+dy*dy < 1050 {
				c = color.RGBA{255, 234, 173, 255}
			}
			if y > 140+int(28*math.Sin(u/67)+12*math.Sin(u/22)) {
				c = p[2]
			}
			if y > 173+int(30*math.Cos(u/57)+6*math.Cos(u/18)) {
				c = p[3]
			}
			if y > 212+int(23*math.Sin(u/78)) {
				c = p[4]
			}
			frame.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	err := png.Encode(&b, frame)
	return b.Bytes(), err
}

func seedLab(s *ProjectStore, clips bool) (ProjectDocument, error) {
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
			data, e := labArtwork(i + j)
			if e != nil {
				return nil, e
			}
			if e = importTake("keyframe", fmt.Sprintf("Study %02d.png", j+1), data, j == 0); e != nil {
				return nil, e
			}
		}
		if !clips || i > 1 {
			continue
		}
		if _, e := exec.LookPath("ffmpeg"); e != nil {
			continue
		}
		first := list(list(p, "shots")[i], "assets")[0]
		input := filepath.Join(s.path, id, shotText(first, "path"))
		clip, e := runMedia(10*time.Second, "ffmpeg", "-v", "error", "-nostdin", "-loop", "1", "-i", input, "-t", fmt.Sprint(2+i*2), "-an", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-threads", "2", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1")
		if e == nil && len(clip) > 0 {
			if e = importTake("clip", "Timing study.mp4", clip, true); e != nil {
				return nil, e
			}
		}
	}
	s.labSample = id
	return p, nil
}
