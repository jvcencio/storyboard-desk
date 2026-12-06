package main

import (
	"math"
	"testing"
)

func TestFramePosedActors(t *testing.T) {
	spec := defaultBlockingScene()
	spec.Camera.Pan, spec.Camera.Tilt = 24, -13
	spec.Actors[0].Pose, spec.Actors[0].Arms = "kneel", "raise"
	spec.Actors[1].Pose, spec.Actors[1].Heading = "lie", 70
	for _, aspect := range []string{"16:9", "1:1", "9:16"} {
		c, err := frameBlockingActors(spec, aspect)
		if err != nil {
			t.Fatal(aspect, err)
		}
		if c.Pan != spec.Camera.Pan || c.Tilt != spec.Camera.Tilt || c.Lens != spec.Camera.Lens {
			t.Fatalf("%s changed lens or angle: %+v", aspect, c)
		}
		// Project the posed bounds through the camera that the editor will save.
		// The 1 mm rounding of its position allows a small subpixel tolerance.
		for _, actor := range spec.Actors {
			low, high := figureExtent(poseFigure(actor))
			for _, x := range []float64{low.X, high.X} {
				for _, y := range []float64{low.Y, high.Y} {
					for _, z := range []float64{low.Z, high.Z} {
						v := (point3{x - c.X, y - c.Y, z - c.Z}).turned(-c.Pan * math.Pi / 180).pitched(-c.Tilt * math.Pi / 180)
						sx := 0.5 - v.X*c.Lens/(36*v.Z)
						sy := 0.5 + v.Y*c.Lens*blockingAspect(aspect)/(36*v.Z)
						if v.Z >= -0.1 || sx < 0.079 || sx > 0.921 || sy < 0.079 || sy > 0.921 {
							t.Fatalf("%s: %s outside the frame: %.4f, %.4f, depth %.3f", aspect, actor.Name, sx, sy, -v.Z)
						}
					}
				}
			}
		}
	}
}

func TestFrameActorsCameraTravel(t *testing.T) {
	spec := defaultBlockingScene()
	spec.Actors = spec.Actors[:1]
	spec.Actors[0].Z = -5
	spec.Camera.Lens = 18
	c, err := frameBlockingActors(spec, "9:16")
	if err != nil || c.Z != cameraMinPosition.Z {
		t.Fatalf("wide shot at the back of the stage: %+v, %v", c, err)
	}
	spec = defaultBlockingScene()
	spec.Actors[0].X, spec.Actors[1].X, spec.Camera.Lens = -8, 8, 100
	if c, err := frameBlockingActors(spec, "16:9"); err == nil || c != spec.Camera {
		t.Fatalf("unreachable framing changed the camera: %+v, %v", c, err)
	}
}
