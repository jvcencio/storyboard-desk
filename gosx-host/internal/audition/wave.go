package audition

import (
	"encoding/binary"
	"math"
)

// Store the highest absolute sample across channels in 2 ms buckets. At
// 12 kHz, ten minutes requires 300,000 bytes per take after decoding.
const WaveRate = 12000
const WaveStep = 2
const SamplesPerPeak = WaveRate * WaveStep / 1000
const MaxWaveDuration = 10 * 60 * 1000
const MaxWaveBytes = 64 << 20

type Envelope []byte

// Merge one block of Float32 channel samples from a browser AudioBuffer.
// The WASM adapter passes blocks aligned to the start of a peak bucket.
func (env Envelope) Merge(block []byte) {
	for i := 0; i < len(env) && len(block) >= 4; i++ {
		var peak float32
		n := min(len(block)/4, SamplesPerPeak)
		for j := 0; j < n; j++ {
			s := math.Float32frombits(binary.LittleEndian.Uint32(block))
			block = block[4:]
			if s < 0 {
				s = -s
			}
			if s > peak {
				peak = s
			}
		}
		env[i] = max(env[i], byte(min(1, peak)*255+.5))
	}
}

// Keep the playhead centered when the user zooms, clamping at either end.
func WaveWindow(at, duration, width int64) (int64, int64) {
	if width <= 0 || width >= duration {
		return 0, duration
	}
	start := min(max(0, at-width/2), duration-width)
	return start, start + width
}

// A whole bar may span hundreds of buckets when zoomed out. Retain
// transients, including when a bucket straddles a pixel boundary.
func (env Envelope) Bars(start, end int64, width int) []byte {
	if start < 0 || end <= start || width < 1 {
		return nil
	}
	bars := make([]byte, width)
	for i := range bars {
		from := (start + int64(i)*(end-start)/int64(width)) / WaveStep
		to := (start + (int64(i+1)*(end-start)+int64(width)-1)/int64(width) + WaveStep - 1) / WaveStep
		for j := from; j < min(to, int64(len(env))); j++ {
			bars[i] = max(bars[i], env[j])
		}
	}
	return bars
}
