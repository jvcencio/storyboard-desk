package main

import (
	"fmt"
	"math"

	"m31labs.dev/gosx/scene"
)

func (c blockingCamera) verticalFOV(aspect float64) float64 {
	return 2 * math.Atan(36/(2*c.Lens*aspect)) * 180 / math.Pi
}

// frameBlockingActors fits the posed bodies, excluding the floor, shadows
// and camera guides. Working in the camera's heading lets GoSX keep the pan.
func frameBlockingActors(spec blockingScene, aspect string) (blockingCamera, error) {
	c := spec.Camera
	pan, pitch := c.Pan*math.Pi/180, -c.Tilt*math.Pi/180
	points := make([]scene.Vector3, 0, 8*len(spec.Actors))
	for _, actor := range spec.Actors {
		low, high := figureExtent(poseFigure(actor))
		for _, x := range []float64{low.X, high.X} {
			for _, y := range []float64{low.Y, high.Y} {
				for _, z := range []float64{low.Z, high.Z} {
					p := (point3{x, y, z}).turned(-pan)
					points = append(points, scene.Vec3(p.X, p.Y, p.Z))
				}
			}
		}
	}
	const margin = 0.08
	ratio := blockingAspect(aspect)
	fit, err := scene.FitPerspectivePoints(points, scene.PerspectiveFit{
		Aspect: ratio, Pitch: pitch, FOV: c.verticalFOV(ratio), Near: 0.1, Far: 100,
		Left: margin, Right: 1 - margin, Top: margin, Bottom: 1 - margin,
	})
	if err != nil {
		return c, err
	}
	pos := (point3{fit.Position.X, fit.Position.Y, fit.Position.Z}).turned(pan)
	// A close-up at the back of the stage can put the ideal camera behind
	// its travel stop. Start at the nearest legal position, then dolly back
	// just enough for the same margins from that position.
	pos.X = min(max(pos.X, cameraMinPosition.X), cameraMaxPosition.X)
	pos.Y = min(max(pos.Y, cameraMinPosition.Y), cameraMaxPosition.Y)
	pos.Z = min(max(pos.Z, cameraMinPosition.Z), cameraMaxPosition.Z)
	origin := pos.turned(-pan)
	halfHeight := math.Tan(fit.FOV*math.Pi/360) * (1 - 2*margin)
	var dolly float64
	for _, p := range points {
		local := (point3{p.X, p.Y, p.Z}).minus(origin).pitched(pitch)
		depth := max(0.1, math.Abs(local.X)/(halfHeight*ratio), math.Abs(local.Y)/halfHeight)
		dolly = max(dolly, depth+local.Z)
	}
	pos = pos.plus((point3{Z: dolly}).pitched(-pitch).turned(pan))
	millimetres := func(n float64) float64 { return math.Round(n*1000) / 1000 }
	c.X, c.Y, c.Z = millimetres(pos.X), millimetres(pos.Y), millimetres(pos.Z)
	if c.X < cameraMinPosition.X || c.X > cameraMaxPosition.X || c.Y < cameraMinPosition.Y || c.Y > cameraMaxPosition.Y || c.Z < cameraMinPosition.Z || c.Z > cameraMaxPosition.Z {
		return spec.Camera, fmt.Errorf("The framing exceeds the camera's travel. Try a wider lens, a different angle, or move the actors closer together.")
	}
	return c, nil
}
