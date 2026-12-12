package audition

import (
	"encoding/binary"
	"math"
	"strings"
	"unicode"
)

const WorkingRate = 44100
const MaxWorkingMS = 6 * 60 * 1000

// Header for the lab's 16-bit little-endian PCM files. All callers bound the
// sample count to a few minutes, well below the RIFF size limit.
func PCMHeader(frames, channels, rate int) [44]byte {
	var h [44]byte
	le := binary.LittleEndian
	data := frames * channels * 2
	copy(h[:], "RIFF")
	le.PutUint32(h[4:], uint32(36+data))
	copy(h[8:], "WAVEfmt ")
	le.PutUint32(h[16:], 16)
	le.PutUint16(h[20:], 1)
	le.PutUint16(h[22:], uint16(channels))
	le.PutUint32(h[24:], uint32(rate))
	le.PutUint32(h[28:], uint32(rate*channels*2))
	le.PutUint16(h[32:], uint16(channels*2))
	le.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	le.PutUint32(h[40:], uint32(data))
	return h
}

// Copy one planar Float32 browser channel into an interleaved PCM chunk.
func WriteChannel(dst, src []byte, ch, channels int) {
	le := binary.LittleEndian
	for i := 0; i < len(src)/4; i++ {
		s := float64(math.Float32frombits(le.Uint32(src[i*4:])))
		if math.IsNaN(s) {
			s = 0
		}
		sample := int16(min(32767, max(-32768, math.Round(32768*s))))
		le.PutUint16(dst[2*(i*channels+ch):], uint16(sample))
	}
}

// A short, portable name keeps the sheet's track field consistent with the
// browser download. Include some of the hash to distinguish successive mixes.
func WorkingName(name, hash string) string {
	if strings.HasSuffix(strings.ToLower(name), ".mp3") {
		name = name[:len(name)-4]
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("\\/:*?\"<>|", r) {
			return '-'
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 36 {
		name = string(r[:36])
	}
	name = strings.Trim(name, " .-")
	if name == "" {
		name = "Recording"
	}
	if len(hash) >= 8 {
		name += " " + hash[:8]
	}
	return name + " - working.wav"
}
