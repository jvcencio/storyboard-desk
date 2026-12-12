package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os/exec"
	"sync"
	"time"
)

// The sample uses its own artwork, including for the movie frames. The camera
// tracks across four planes at different speeds. No project files are inputs.
const (
	labWidth  = 640
	labHeight = 360
	labFPS    = 24
)

type ink = color.RGBA

func labInk(r, g, b byte) ink { return color.RGBA{R: r, G: g, B: b, A: 255} }

func mixInk(a, b ink, t float64) ink {
	t = min(1, max(0, t))
	channel := func(a, b byte) byte { return byte(float64(a)*(1-t) + float64(b)*t + .5) }
	return labInk(channel(a.R, b.R), channel(a.G, b.G), channel(a.B, b.B))
}

func labArtwork(variant int) ([]byte, error) {
	var out bytes.Buffer
	err := png.Encode(&out, labFrame(variant, 0))
	return out.Bytes(), err
}

// Keep a single encoded copy across repeated demos in the same process.
// Each project imports a private copy through the normal media store.
var labMovies = [...]func() ([]byte, error){
	sync.OnceValues(func() ([]byte, error) { return renderLabMovie(0, 2) }),
	sync.OnceValues(func() ([]byte, error) { return renderLabMovie(1, 4) }),
}

type labFilm struct {
	shot, frame, frames int
	pending             []byte
}

func (f *labFilm) Read(b []byte) (int, error) {
	if len(f.pending) == 0 {
		if f.frame == f.frames {
			return 0, io.EOF
		}
		f.pending = labFrame(f.shot, float64(f.frame)/labFPS).Pix
		f.frame++
	}
	n := copy(b, f.pending)
	f.pending = f.pending[n:]
	return n, nil
}
func renderLabMovie(shot, seconds int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, videoTool("ffmpeg"), "-v", "error", "-nostdin", "-f", "rawvideo", "-pixel_format", "rgba", "-video_size", "640x360", "-framerate", "24", "-i", "pipe:0", "-an", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-threads", "2", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1")
	cmd.Stdin = &labFilm{shot: shot, frames: labFPS * seconds}
	cmd.Env = childEnvironment()
	return cmd.Output()
}

func labFrame(variant int, seconds float64) *image.RGBA {
	frame := image.NewRGBA(image.Rect(0, 0, labWidth, labHeight))
	// Sunset and dawn studies share the same valley and tree line.
	type palette struct{ zenith, horizon, ridge, shadow, forest ink }
	palettes := [...]palette{
		{labInk(51, 83, 111), labInk(255, 170, 102), labInk(192, 102, 69), labInk(74, 69, 88), labInk(18, 44, 55)},
		{labInk(73, 107, 135), labInk(255, 212, 156), labInk(168, 129, 121), labInk(79, 89, 111), labInk(20, 41, 54)},
		{labInk(46, 119, 131), labInk(255, 226, 152), labInk(137, 162, 140), labInk(45, 104, 112), labInk(13, 56, 65)},
		{labInk(73, 57, 106), labInk(255, 150, 113), labInk(183, 85, 94), labInk(92, 58, 90), labInk(27, 33, 64)},
	}
	p := palettes[variant%len(palettes)]
	sun := labInk(255, 247, 193)
	sx := []int{423, 294, 234, 165, 219, 365, 455, 375, 328}[variant%9] - int(2*seconds)
	sy := []int{133, 93, 78, 117, 79}[variant%5] - int(10*seconds)
	radius := []int{41, 25, 32, 50, 31}[variant%5]
	for y := 0; y < labHeight; y++ {
		sky := mixInk(p.zenith, p.horizon, float64(y)/165)
		for x := 0; x < labWidth; x++ {
			r2 := (sx-x)*(sx-x) + (sy-y)*(sy-y)
			c := mixInk(sky, sun, 3800/float64(6800+r2))
			if r2 <= radius*radius {
				c = sun
			}
			frame.SetRGBA(x, y, c)
		}
	}
	// Long narrow streaks soften the sky. Each has a slightly different drift.
	for i := 0; i < 16; i++ {
		cx := (i*137+variant*31)%760 - 65 + int(float64(2+i%4)*seconds)
		cy := 42 + i*53%104
		w := 29 + (i*67)%120
		for j := -w; j < w; j++ {
			h := (w - absLab(j)) * (i%4 + 2) / w
			for y := cy - h; y < cy+1; y++ {
				frame.SetRGBA(cx+j, y, mixInk(frame.RGBAAt(cx+j, y), sun, .21))
			}
		}
	}
	// Distant ridges get progressively warmer. A second, jagged contour
	// delineates the ridgeline catching the first sunlight.
	seed := float64(variant * 133)
	for layer := 0; layer < 3; layer++ {
		col := []ink{mixInk(p.ridge, p.horizon, .47), p.ridge, p.shadow}[layer]
		for x := 0; x < labWidth; x++ {
			u := float64(x) + seed + []float64{3, 7, 15}[layer]*seconds
			v := u + float64(layer*93)
			ridge := 31*math.Sin(v/74) + 12*math.Sin(v/21) + 4*math.Cos(v/6) + 1.8*math.Sin(v/2)
			y0 := int(float64(148+layer*37) + ridge)
			if variant == 1 || variant == 2 {
				y0 -= 18
			}
			if layer == 2 {
				y0 += int(26 * math.Cos((float64(x)-310+seconds*15)/108))
			}
			glint := max(0, int(4+7*math.Cos(v/14)+3*math.Sin(v/3)))
			for y := y0; y < labHeight; y++ {
				c := mixInk(col, p.horizon, .35*float64(y-100-layer*36)/100)
				if layer != 2 && y < y0+glint {
					c = mixInk(c, p.horizon, .46)
				}
				frame.SetRGBA(x, y, c)
			}
		}
	}
	// A foreshortened ribbon of water, with ripples moving through reflected light.
	shore := []int{254, 219, 198, 248}[variant%4]
	for y := shore; y < labHeight; y++ {
		z := float64(y - shore)
		center := float64(sx) + math.Sin(z/18+seconds*.24)*37
		ripple := math.Sin(z*2.67-seconds*7) + math.Cos(z*1.65+seconds*4)
		width := int(24 + 2.3*z + 12*ripple)
		if variant == 2 {
			width += 198
		}
		c := mixInk(p.horizon, p.shadow, .27+.004*z+.065*ripple)
		for x := int(center) - width; x <= int(center)+width; x++ {
			fill := c
			if absLab(x-sx-int(12*ripple)) < int(19+.2*z+13*ripple) && ripple > .1 {
				fill = mixInk(c, sun, .84)
			}
			frame.SetRGBA(x, y, fill)
		}
	}
	// The foreground glides faster than the mountains across the opening.
	for i, speed := range []float64{24, 66} {
		c := mixInk(p.forest, p.shadow, .33*float64(1-i))
		for x := 0; x < labWidth; x++ {
			u := float64(x) + seconds*speed
			y0 := int(float64(208+61*i) + 100*math.Cos((u-float64(sx)-seed*.08)/214) + 12*math.Sin((u+seed)/42))
			if variant == 2 {
				y0 += 48
			}
			for y := y0; y < labHeight; y++ {
				frame.SetRGBA(x, y, c)
			}
			world := x + int(speed*seconds)
			spacing := 6 + 19*i
			if world%spacing == 0 {
				h := 10 + (world*73+variant*91)%31
				if i == 1 {
					h += h * absLab(world-sx) / 105
				}
				labPine(frame, x, y0+6, h, c)
			}
		}
	}
	for i := 0; i < 5; i++ {
		u := float64(i)
		x := 126 + int(22*u+seconds*72) + variant%3*60
		y := 80 + int(9*math.Sin(u*1.8)-seconds*13) + variant%4*6
		wing := math.Cos(seconds*10+u*1.3) * .46
		for j := -7 + i/2; j <= 7-i/2; j++ {
			k := float64(absLab(j))
			a := y - int(wing*k+.14*k*(7-k))
			frame.SetRGBA(x+j, a, p.forest)
			if k < 5 {
				frame.SetRGBA(x+j, a+1, p.forest)
			}
		}
	}
	return frame
}

func absLab(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func labPine(frame *image.RGBA, x, base, height int, c ink) {
	for j := 0; j < height; j++ {
		period := max(2, height/8)
		width := (j + 1) * (period + j%period) / (10 * period)
		if j > height*9/10 {
			width = height / 65
		}
		for k := -width; k <= width; k++ {
			frame.SetRGBA(x+k, base-height+j, c)
		}
	}
}
