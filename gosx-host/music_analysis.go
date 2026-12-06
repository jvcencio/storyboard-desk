package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"sync"

	"m31labs.dev/gosx/game/audio/speech/loudness"
)

const (
	waveformBucketCount   = 240
	spectrumBinCount      = 240
	maxAnalysisWAVBytes   = 128 << 20 // 128 MiB bounded read for waveform analysis
	maxAnalysisFrames     = 14_400_000
	maxBeatMarkers        = 64
	maxWaveformCacheSize  = 64
	wavChunkReadBufferLen = 64 * 1024
)

// WaveformBucket summarizes one time slice of the soundtrack envelope.
type WaveformBucket struct {
	StartSeconds float64 `json:"start_seconds"`
	EndSeconds   float64 `json:"end_seconds"`
	RMS          float64 `json:"rms"`
	Peak         float64 `json:"peak"`
}

// SpectrumFrame holds normalized low/mid/high band energy for one time slice,
// usable by the waveform HUD and audio-reactive shaders (gosx:data:spectrum).
type SpectrumFrame struct {
	TimeSeconds float64 `json:"time_seconds"`
	Low         float64 `json:"low"`
	Mid         float64 `json:"mid"`
	High        float64 `json:"high"`
}

// BeatMarker identifies a detected rhythmic transient / onset timestamp.
type BeatMarker struct {
	TimeSeconds float64 `json:"time_seconds"`
	Strength    float64 `json:"strength"`
}

// LoudnessSummary carries ITU-R BS.1770-4 loudness and 4x true peak metrics.
type LoudnessSummary struct {
	LUFS       float64 `json:"lufs"`
	PeakDBFS   float64 `json:"peak_dbfs"`
	TruePeakDB float64 `json:"true_peak_dbtp"`
	Silent     bool    `json:"silent"`
	Badge      string  `json:"badge"`
}

// WaveformAnalysis is the cached analysis payload for a project's soundtrack.
type WaveformAnalysis struct {
	ProjectID       string           `json:"project_id"`
	TrackSHA256     string           `json:"track_sha256"`
	TrackName       string           `json:"track_name,omitempty"`
	DurationSeconds float64          `json:"duration_seconds"`
	SampleRate      int              `json:"sample_rate"`
	Channels        int              `json:"channels"`
	BitsPerSample   int              `json:"bits_per_sample"`
	Loudness        LoudnessSummary  `json:"loudness"`
	Buckets         []WaveformBucket `json:"buckets"`
	Beats           []BeatMarker     `json:"beats"`
	BeatTimes       []float64        `json:"beat_times"`
	Spectrum        []SpectrumFrame  `json:"spectrum"`
}

type decodedWAV struct {
	Samples         []float64
	SampleRate      int
	EffectiveRate   int
	Channels        int
	BitsPerSample   int
	DurationSeconds float64
}

type wavDataRange struct {
	offset int64
	size   int64
}

type waveformCacheKey struct {
	storePath   string
	projectID   string
	trackSHA256 string
}

type waveformCache struct {
	mu      sync.RWMutex
	entries map[waveformCacheKey]*WaveformAnalysis
	order   []waveformCacheKey
	hits    int64
	misses  int64
}

func newWaveformCache() *waveformCache {
	return &waveformCache{entries: make(map[waveformCacheKey]*WaveformAnalysis)}
}

var defaultWaveformCache = newWaveformCache()

func (c *waveformCache) get(key waveformCacheKey) (*WaveformAnalysis, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if analysis, ok := c.entries[key]; ok {
		c.hits++
		return analysis, true
	}
	return nil, false
}

func (c *waveformCache) put(key waveformCacheKey, analysis *WaveformAnalysis) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; !exists {
		if len(c.order) >= maxWaveformCacheSize {
			oldest := c.order[0]
			c.order = c.order[1:]
			delete(c.entries, oldest)
		}
		c.order = append(c.order, key)
	}
	c.entries[key] = analysis
	c.misses++
}

func (c *waveformCache) stats() (hits, misses int64) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.hits, c.misses
}

func finiteOr(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

func roundTo(v float64, decimals int) float64 {
	v = finiteOr(v, 0)
	scale := math.Pow(10, float64(decimals))
	return math.Round(v*scale) / scale
}

func clamp01(v float64) float64 {
	v = finiteOr(v, 0)
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// decodePCMWAV parses and downmixes an 8/16/24/32-bit integer or 32-bit float
// PCM RIFF WAVE stream to mono float64 samples in [-1, 1] with strict bounds.
func decodePCMWAV(r io.ReaderAt, size int64) (decodedWAV, error) {
	if size < 44 {
		return decodedWAV{}, fmt.Errorf("use a readable PCM WAV soundtrack")
	}
	if size > maxAnalysisWAVBytes {
		return decodedWAV{}, fmt.Errorf("soundtrack exceeds %d MiB analysis limit", maxAnalysisWAVBytes>>20)
	}
	head := make([]byte, 12)
	if _, err := r.ReadAt(head, 0); err != nil || string(head[:4]) != "RIFF" || string(head[8:12]) != "WAVE" {
		return decodedWAV{}, fmt.Errorf("use a readable PCM WAV soundtrack")
	}

	var (
		formatTag     uint16
		channels      uint16
		sampleRate    uint32
		blockAlign    uint16
		bitsPerSample uint16
		hasFmt        bool
		dataRanges    []wavDataRange
		totalData     int64
	)

	chunkHead := make([]byte, 8)
	for offset := int64(12); offset+8 <= size; {
		if _, err := r.ReadAt(chunkHead, offset); err != nil {
			return decodedWAV{}, err
		}
		chunkSize := int64(binary.LittleEndian.Uint32(chunkHead[4:8]))
		offset += 8
		if chunkSize < 0 || chunkSize > size-offset {
			return decodedWAV{}, fmt.Errorf("WAV soundtrack is truncated")
		}
		switch string(chunkHead[:4]) {
		case "fmt ":
			if chunkSize < 16 || chunkSize > 4096 {
				return decodedWAV{}, fmt.Errorf("invalid PCM format chunk")
			}
			buf := make([]byte, chunkSize)
			if _, err := r.ReadAt(buf, offset); err != nil {
				return decodedWAV{}, err
			}
			tag := binary.LittleEndian.Uint16(buf[0:2])
			if tag == 0xfffe && chunkSize >= 40 {
				sub := binary.LittleEndian.Uint16(buf[24:26])
				if sub == 1 || sub == 3 {
					tag = sub
				}
			}
			if tag != 1 && tag != 3 {
				return decodedWAV{}, fmt.Errorf("soundtrack must be PCM WAV")
			}
			formatTag = tag
			channels = binary.LittleEndian.Uint16(buf[2:4])
			sampleRate = binary.LittleEndian.Uint32(buf[4:8])
			blockAlign = binary.LittleEndian.Uint16(buf[12:14])
			bitsPerSample = binary.LittleEndian.Uint16(buf[14:16])
			hasFmt = true
		case "data":
			if chunkSize > 0 {
				dataRanges = append(dataRanges, wavDataRange{offset: offset, size: chunkSize})
				totalData += chunkSize
			}
		}
		offset += chunkSize + (chunkSize % 2)
	}

	if !hasFmt || channels < 1 || channels > 8 || sampleRate == 0 || sampleRate > 384000 {
		return decodedWAV{}, fmt.Errorf("invalid PCM WAV channels or sample rate")
	}
	validBits := bitsPerSample == 8 || bitsPerSample == 16 || bitsPerSample == 24 || bitsPerSample == 32
	if formatTag == 3 {
		validBits = bitsPerSample == 32
	}
	bytesPerSample := int(bitsPerSample / 8)
	if !validBits || blockAlign != channels*(bitsPerSample/8) || totalData <= 0 || totalData%int64(blockAlign) != 0 {
		return decodedWAV{}, fmt.Errorf("invalid PCM WAV bit depth or sample data")
	}

	totalFrames := totalData / int64(blockAlign)
	duration := float64(totalFrames) / float64(sampleRate)
	if duration <= 0 || duration > 7200 {
		return decodedWAV{}, fmt.Errorf("soundtrack duration is out of bounds")
	}

	stride := 1
	if totalFrames > maxAnalysisFrames {
		stride = int((totalFrames + maxAnalysisFrames - 1) / maxAnalysisFrames)
	}
	outFrames := int((totalFrames + int64(stride) - 1) / int64(stride))
	samples := make([]float64, 0, outFrames)

	frameBytes := int(blockAlign)
	bufFrames := max(1, wavChunkReadBufferLen/frameBytes)
	buf := make([]byte, bufFrames*frameBytes)
	chCount := int(channels)
	invCh := 1.0 / float64(chCount)
	var frameIndex int64

	for _, dr := range dataRanges {
		rem := dr.size
		pos := dr.offset
		for rem > 0 {
			toRead := int64(len(buf))
			if toRead > rem {
				toRead = rem
			}
			toRead -= toRead % int64(frameBytes)
			if toRead == 0 {
				break
			}
			if _, err := r.ReadAt(buf[:toRead], pos); err != nil {
				return decodedWAV{}, err
			}
			frames := int(toRead) / frameBytes
			for f := 0; f < frames; f++ {
				if frameIndex%int64(stride) == 0 {
					base := f * frameBytes
					var sum float64
					for c := 0; c < chCount; c++ {
						off := base + c*bytesPerSample
						sum += decodePCMSample(buf[off:off+bytesPerSample], formatTag, bitsPerSample)
					}
					s := sum * invCh
					if s > 1 {
						s = 1
					} else if s < -1 {
						s = -1
					}
					samples = append(samples, s)
				}
				frameIndex++
			}
			pos += toRead
			rem -= toRead
		}
	}

	if len(samples) == 0 {
		return decodedWAV{}, fmt.Errorf("soundtrack contains no readable audio frames")
	}
	effectiveRate := max(1, int(sampleRate)/stride)
	return decodedWAV{
		Samples:         samples,
		SampleRate:      int(sampleRate),
		EffectiveRate:   effectiveRate,
		Channels:        int(channels),
		BitsPerSample:   int(bitsPerSample),
		DurationSeconds: duration,
	}, nil
}

func decodePCMSample(b []byte, formatTag, bits uint16) float64 {
	if formatTag == 3 {
		v := float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
		return finiteOr(v, 0)
	}
	switch bits {
	case 8:
		return (float64(b[0]) - 128.0) / 128.0
	case 16:
		return float64(int16(binary.LittleEndian.Uint16(b))) / 32768.0
	case 24:
		v := int32(b[0]) | int32(b[1])<<8 | int32(b[2])<<16
		if v&0x800000 != 0 {
			v |= ^0xffffff
		}
		return float64(v) / 8388608.0
	case 32:
		return float64(int32(binary.LittleEndian.Uint32(b))) / 2147483648.0
	default:
		return 0
	}
}

// analyzeDecodedWAV runs ITU-R BS.1770-4 loudness metering (GoSX speech/loudness),
// waveform envelope bucketing, transient onset detection, and 3-band spectrum binning.
func analyzeDecodedWAV(projectID, sha, name string, w decodedWAV) *WaveformAnalysis {
	audio := loudness.Audio{Rate: w.EffectiveRate, Samples: w.Samples}
	rep := loudness.Measure(audio)

	lufs := finiteOr(rep.LUFS, -200)
	peakDB := finiteOr(rep.PeakDBFS, -200)
	truePeakDB := finiteOr(rep.TruePeakDB, -200)
	silent := lufs <= -199 || peakDB <= -199
	badge := fmt.Sprintf("%.1f LUFS · %.1f dBTP", lufs, truePeakDB)
	if silent {
		badge = "Silent · -∞ LUFS · -∞ dBTP"
	}

	buckets := computeWaveformBuckets(w.Samples, w.DurationSeconds, waveformBucketCount)
	beats := detectBeatOnsets(w.Samples, w.EffectiveRate, w.DurationSeconds, maxBeatMarkers)
	beatTimes := make([]float64, len(beats))
	for i, b := range beats {
		beatTimes[i] = b.TimeSeconds
	}
	spectrum := computeSpectrumBands(w.Samples, w.EffectiveRate, w.DurationSeconds, spectrumBinCount)

	return &WaveformAnalysis{
		ProjectID:       projectID,
		TrackSHA256:     sha,
		TrackName:       name,
		DurationSeconds: roundTo(w.DurationSeconds, 3),
		SampleRate:      w.SampleRate,
		Channels:        w.Channels,
		BitsPerSample:   w.BitsPerSample,
		Loudness: LoudnessSummary{
			LUFS:       roundTo(lufs, 2),
			PeakDBFS:   roundTo(peakDB, 2),
			TruePeakDB: roundTo(truePeakDB, 2),
			Silent:     silent,
			Badge:      badge,
		},
		Buckets:   buckets,
		Beats:     beats,
		BeatTimes: beatTimes,
		Spectrum:  spectrum,
	}
}

func computeWaveformBuckets(samples []float64, duration float64, bucketCount int) []WaveformBucket {
	n := len(samples)
	if n == 0 || bucketCount <= 0 {
		return []WaveformBucket{}
	}
	if n < bucketCount {
		bucketCount = n
	}
	out := make([]WaveformBucket, bucketCount)
	for i := 0; i < bucketCount; i++ {
		start := int(int64(i) * int64(n) / int64(bucketCount))
		end := int(int64(i+1) * int64(n) / int64(bucketCount))
		if end <= start {
			end = min(n, start+1)
		}
		var sumSq, peak float64
		for j := start; j < end; j++ {
			s := samples[j]
			a := math.Abs(s)
			if a > peak {
				peak = a
			}
			sumSq += s * s
		}
		rms := math.Sqrt(sumSq / float64(end-start))
		out[i] = WaveformBucket{
			StartSeconds: roundTo(duration*float64(start)/float64(n), 3),
			EndSeconds:   roundTo(duration*float64(end)/float64(n), 3),
			RMS:          roundTo(clamp01(rms), 4),
			Peak:         roundTo(clamp01(peak), 4),
		}
	}
	return out
}

// detectBeatOnsets finds the strongest rhythmic energy/transient onsets in seconds.
func detectBeatOnsets(samples []float64, rate int, duration float64, limit int) []BeatMarker {
	n := len(samples)
	if n < 64 || rate <= 0 || duration <= 0 || limit <= 0 {
		return []BeatMarker{}
	}
	hop := max(32, rate/100) // ~10ms hop
	win := max(64, rate/40)  // ~25ms analysis window
	if n < win {
		return []BeatMarker{}
	}
	frameCount := 1 + (n-win)/hop
	if frameCount < 3 {
		return []BeatMarker{}
	}

	rms := make([]float64, frameCount)
	hf := make([]float64, frameCount)
	for f := 0; f < frameCount; f++ {
		base := f * hop
		var sumSq, diffSq float64
		prev := samples[base]
		for j := 0; j < win; j++ {
			s := samples[base+j]
			sumSq += s * s
			d := s - prev
			diffSq += d * d
			prev = s
		}
		inv := 1.0 / float64(win)
		rms[f] = math.Sqrt(sumSq * inv)
		hf[f] = math.Sqrt(diffSq * inv)
	}

	// Positive log-energy + high-frequency transient flux.
	novelty := make([]float64, frameCount)
	var maxNov float64
	for f := 1; f < frameCount; f++ {
		dE := math.Log1p(25*rms[f]) - math.Log1p(25*rms[f-1])
		dHF := math.Log1p(25*hf[f]) - math.Log1p(25*hf[f-1])
		var score float64
		if dE > 0 {
			score += dE
		}
		if dHF > 0 {
			score += 0.5 * dHF
		}
		novelty[f] = score
		if score > maxNov {
			maxNov = score
		}
	}
	if maxNov <= 0.02 {
		return []BeatMarker{}
	}

	// Adaptive local threshold + refractory peak picking (~180ms minimum spacing).
	halfLocal := max(4, int(math.Round(0.25*float64(rate)/float64(hop))))
	minGapFrames := max(2, int(math.Round(0.18*float64(rate)/float64(hop))))
	type candidate struct {
		frame    int
		strength float64
	}
	var peaks []candidate
	for f := 1; f < frameCount-1; f++ {
		v := novelty[f]
		if v <= 0.03 || rms[f] < 0.015 {
			continue
		}
		if v < novelty[f-1] || v < novelty[f+1] {
			continue
		}
		lo := max(0, f-halfLocal)
		hi := min(frameCount-1, f+halfLocal)
		var mean float64
		for k := lo; k <= hi; k++ {
			mean += novelty[k]
		}
		mean /= float64(hi - lo + 1)
		var variance float64
		for k := lo; k <= hi; k++ {
			diff := novelty[k] - mean
			variance += diff * diff
		}
		std := math.Sqrt(variance / float64(hi-lo+1))
		threshold := math.Max(0.05, mean+1.1*std)
		if v < threshold {
			continue
		}
		// Enforce minimum refractory spacing, retaining the stronger transient.
		if len(peaks) > 0 && f-peaks[len(peaks)-1].frame < minGapFrames {
			if v > peaks[len(peaks)-1].strength {
				peaks[len(peaks)-1] = candidate{frame: f, strength: v}
			}
			continue
		}
		peaks = append(peaks, candidate{frame: f, strength: v})
	}
	if len(peaks) == 0 {
		return []BeatMarker{}
	}

	// Keep the top N strongest rhythmic onsets, then sort chronologically.
	if len(peaks) > limit {
		sort.Slice(peaks, func(i, j int) bool {
			return peaks[i].strength > peaks[j].strength
		})
		peaks = peaks[:limit]
		sort.Slice(peaks, func(i, j int) bool {
			return peaks[i].frame < peaks[j].frame
		})
	}

	topStrength := 0.0
	for _, p := range peaks {
		if p.strength > topStrength {
			topStrength = p.strength
		}
	}
	if topStrength <= 0 {
		topStrength = 1
	}

	out := make([]BeatMarker, len(peaks))
	for i, p := range peaks {
		t := float64(p.frame*hop) / float64(rate)
		if t > duration {
			t = duration
		}
		out[i] = BeatMarker{
			TimeSeconds: roundTo(t, 3),
			Strength:    roundTo(clamp01(p.strength/topStrength), 3),
		}
	}
	return out
}

// computeSpectrumBands splits audio in O(N) into low (<250 Hz), mid (250–2500 Hz),
// and high (>2500 Hz) bands using cascaded first-order crossovers and bins RMS energy.
func computeSpectrumBands(samples []float64, rate int, duration float64, binCount int) []SpectrumFrame {
	n := len(samples)
	if n == 0 || rate <= 0 || binCount <= 0 {
		return []SpectrumFrame{}
	}
	if n < binCount {
		binCount = n
	}

	nyquist := 0.45 * float64(rate)
	fcLow := math.Min(250.0, nyquist*0.35)
	fcHigh := math.Min(2500.0, nyquist*0.85)
	if fcHigh <= fcLow {
		fcHigh = math.Min(nyquist, fcLow*2)
	}
	alphaLow := 1 - math.Exp(-2*math.Pi*fcLow/float64(rate))
	alphaHigh := 1 - math.Exp(-2*math.Pi*fcHigh/float64(rate))

	lowRMS := make([]float64, binCount)
	midRMS := make([]float64, binCount)
	highRMS := make([]float64, binCount)

	var lpLow, lpHigh float64
	var maxBand float64
	for i := 0; i < binCount; i++ {
		start := int(int64(i) * int64(n) / int64(binCount))
		end := int(int64(i+1) * int64(n) / int64(binCount))
		if end <= start {
			end = min(n, start+1)
		}
		var sumLow, sumMid, sumHigh float64
		for j := start; j < end; j++ {
			x := samples[j]
			lpLow += alphaLow * (x - lpLow)
			lpHigh += alphaHigh * (x - lpHigh)
			lo := lpLow
			mid := lpHigh - lpLow
			hi := x - lpHigh
			sumLow += lo * lo
			sumMid += mid * mid
			sumHigh += hi * hi
		}
		inv := 1.0 / float64(end-start)
		lowRMS[i] = math.Sqrt(sumLow * inv)
		midRMS[i] = math.Sqrt(sumMid * inv)
		highRMS[i] = math.Sqrt(sumHigh * inv)
		if lowRMS[i] > maxBand {
			maxBand = lowRMS[i]
		}
		if midRMS[i] > maxBand {
			maxBand = midRMS[i]
		}
		if highRMS[i] > maxBand {
			maxBand = highRMS[i]
		}
	}

	out := make([]SpectrumFrame, binCount)
	for i := 0; i < binCount; i++ {
		t := duration * (float64(i) + 0.5) / float64(binCount)
		var lo, mid, hi float64
		if maxBand > 1e-9 {
			lo = clamp01(lowRMS[i] / maxBand)
			mid = clamp01(midRMS[i] / maxBand)
			hi = clamp01(highRMS[i] / maxBand)
		}
		out[i] = SpectrumFrame{
			TimeSeconds: roundTo(t, 3),
			Low:         roundTo(lo, 4),
			Mid:         roundTo(mid, 4),
			High:        roundTo(hi, 4),
		}
	}
	return out
}

// analyzeProjectSoundtrack decodes and analyzes the project's attached soundtrack,
// caching the result in memory by (storePath, projectID, trackSHA256).
func analyzeProjectSoundtrack(store *ProjectStore, project ProjectDocument) (*WaveformAnalysis, error) {
	return analyzeProjectSoundtrackWithCache(store, project, defaultWaveformCache)
}

func analyzeProjectSoundtrackWithCache(store *ProjectStore, project ProjectDocument, cache *waveformCache) (*WaveformAnalysis, error) {
	if store == nil || project == nil {
		return nil, fmt.Errorf("project unavailable")
	}
	track := object(project, "soundtrack")
	if track == nil || shotText(track, "path") == "" {
		return nil, ErrNotFound
	}
	projectID := shotText(project, "id")
	sha := shotText(track, "sha256")
	key := waveformCacheKey{storePath: store.path, projectID: projectID, trackSHA256: sha}
	if cache != nil && sha != "" {
		if cached, ok := cache.get(key); ok {
			return cached, nil
		}
	}

	f, err := store.OpenMedia(projectID, shotText(track, "path"))
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("soundtrack file is not readable")
	}
	decoded, err := decodePCMWAV(f, info.Size())
	if err != nil {
		return nil, err
	}
	analysis := analyzeDecodedWAV(projectID, sha, shotText(track, "original_name"), decoded)
	if cache != nil && sha != "" {
		cache.put(key, analysis)
	}
	return analysis, nil
}

// musicWaveform handles GET /music/waveform?project=<id>, returning JSON waveform,
// loudness (LUFS / dBTP), beat markers, and time-indexed spectrum bins.
func (h *workspaceHandler) musicWaveform(rw http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("project")
	if id == "" {
		writeJSONError(rw, http.StatusBadRequest, "project query parameter is required")
		return
	}
	project, err := h.store.Load(id)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, ErrNotFound) || os.IsNotExist(err) {
			status = http.StatusNotFound
		}
		writeJSONError(rw, status, err.Error())
		return
	}
	analysis, err := analyzeProjectSoundtrack(h.store, project)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, ErrNotFound) || os.IsNotExist(err) {
			status = http.StatusNotFound
		}
		writeJSONError(rw, status, err.Error())
		return
	}
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(rw).Encode(analysis)
}

func writeJSONError(rw http.ResponseWriter, status int, message string) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(status)
	_ = json.NewEncoder(rw).Encode(map[string]string{"error": message})
}
