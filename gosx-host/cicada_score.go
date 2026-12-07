package main

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"m31labs.dev/gosx/game/audio/wav"
)

const (
	cicadaPPQ            int64   = 960
	cicadaTicksPerWhole  int64   = cicadaPPQ * 4 // 3840 ticks per whole note
	cicadaTicksPerStep   int64   = cicadaPPQ / 4 // 240 ticks per 16th note
	cicadaMaxBarTicks    int64   = 8 * cicadaTicksPerWhole
	cicadaDefaultTempo   float64 = 130.0
	cicadaMinTempo       float64 = 20.0
	cicadaMaxTempo       float64 = 300.0
	cicadaMaxScoreBytes  int     = 128 << 10
	cicadaMaxSynthSecond float64 = 600.0
	cicadaSynthRate      int     = 44100
)

// CicadaDiagnostic reports a structured line-numbered syntax or timing issue.
type CicadaDiagnostic struct {
	Line    int    `json:"line"`
	Column  int    `json:"column,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// CicadaParseError wraps one or more structured diagnostics from ParseCicadaScore.
type CicadaParseError struct {
	Diagnostics []CicadaDiagnostic
}

func (e *CicadaParseError) Error() string {
	if e == nil || len(e.Diagnostics) == 0 {
		return "invalid Cicada score"
	}
	parts := make([]string, 0, len(e.Diagnostics))
	for _, d := range e.Diagnostics {
		if d.Line > 0 {
			parts = append(parts, fmt.Sprintf("line %d [%s]: %s", d.Line, d.Code, d.Message))
		} else {
			parts = append(parts, fmt.Sprintf("[%s]: %s", d.Code, d.Message))
		}
	}
	return strings.Join(parts, "; ")
}

// CicadaTrack represents a declared track and its voice/synth kind.
type CicadaTrack struct {
	Name  string `json:"name"`
	Voice string `json:"voice"`
	Line  int    `json:"line"`
}

// CicadaPattern represents a declared drum, acid, notes, or performance pattern.
type CicadaPattern struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Line int    `json:"line"`
}

// CicadaScene represents an Edition 1 scene with track bindings and optional scene tempo.
type CicadaScene struct {
	Name          string            `json:"name"`
	TrackBindings map[string]string `json:"track_bindings"`
	Disabled      map[string]bool   `json:"disabled,omitempty"`
	SceneTempo    *float64          `json:"scene_tempo,omitempty"`
	ActiveTracks  int               `json:"active_tracks"`
	Line          int               `json:"line"`
}

// CicadaTempoStep records an exact tempo step on the score's tick timeline.
type CicadaTempoStep struct {
	Bar      int     `json:"bar"`
	Beat     int     `json:"beat"`
	Step     int     `json:"step"`
	Tick     int64   `json:"tick"`
	BPM      float64 `json:"bpm"`
	BPMMilli int64   `json:"bpm_milli"`
	Seconds  float64 `json:"seconds"`
	Line     int     `json:"line"`
}

// CicadaSection is one extracted timeline section with exact bar and second bounds.
type CicadaSection struct {
	Index        int     `json:"index"`
	Scene        string  `json:"scene"`
	Label        string  `json:"label"`
	Kind         string  `json:"kind"`
	BarStart     int     `json:"bar_start"`
	BarCount     int     `json:"bar_count"`
	StartTick    int64   `json:"start_tick"`
	EndTick      int64   `json:"end_tick"`
	StartSeconds float64 `json:"start_seconds"`
	EndSeconds   float64 `json:"end_seconds"`
	Duration     float64 `json:"duration_seconds"`
	BPM          float64 `json:"bpm"`
	EndBPM       float64 `json:"end_bpm,omitempty"`
	ActiveTracks int     `json:"active_tracks"`
	Intensity    float64 `json:"intensity"`
	HasDrums     bool    `json:"has_drums"`
	Note         string  `json:"note"`
}

// CicadaCue represents a section downbeat, arrangement marker, or tempo change cue.
type CicadaCue struct {
	Label        string   `json:"label"`
	StartSeconds float64  `json:"start_seconds"`
	EndSeconds   *float64 `json:"end_seconds,omitempty"`
	Bar          int      `json:"bar"`
	Beat         int      `json:"beat"`
	Kind         string   `json:"kind"`
}

// CicadaScore holds the validated metadata, tempo map, sections, and cues of a .cicada file.
type CicadaScore struct {
	Edition         int                      `json:"edition"`
	Title           string                   `json:"title"`
	TempoBPM        float64                  `json:"tempo_bpm"`
	MeterBeats      int                      `json:"meter_beats"`
	MeterUnit       int                      `json:"meter_unit"`
	KeyRoot         string                   `json:"key_root"`
	KeyMode         string                   `json:"key_mode"`
	Seed            uint32                   `json:"seed"`
	ArrangementMode string                   `json:"arrangement_mode"`
	Tracks          []CicadaTrack            `json:"tracks"`
	Patterns        map[string]CicadaPattern `json:"patterns"`
	Scenes          map[string]CicadaScene   `json:"scenes"`
	TempoChanges    []CicadaTempoStep        `json:"tempo_changes"`
	Sections        []CicadaSection          `json:"sections"`
	Cues            []CicadaCue              `json:"cues"`
	TotalBars       int                      `json:"total_bars"`
	TotalTicks      int64                    `json:"total_ticks"`
	DurationSeconds float64                  `json:"duration_seconds"`
}

// CicadaStarter describes one built-in starter score quick-load preset.
type CicadaStarter struct {
	ID          string
	Name        string
	Badge       string
	Description string
	Source      string
}

var cicadaStarterScores = []CicadaStarter{
	{
		ID:          "neon-drive",
		Name:        "Neon Drive (Synthwave 124 BPM)",
		Badge:       "Edition 1 · 4/4 · A Minor",
		Description: "Four-part synthwave arc (Intro, Verse, Chorus, Outro) building from warm chords and bass to full drums and acid lead.",
		Source: `// Neon Drive — Edition 1 synthwave score for music-video storyboarding
title "Neon Drive"
tempo 124
meter 4/4
key a minor
seed 4242

track drums drums {}
track bass fm_bass {}
track chords poly_keys {
  octave = 3
}
track lead acid {
  cutoff = 920Hz
}

pattern pulse_drums drums {
  bd: X... .... X... ....
  sd: .... X... .... X...
  ch: x.x. x.x. x.x. x.x.
}

pattern bass_line {
  1 . . 1 . . 5, . 6, . . 6, . . 7, .
}

pattern pad_chords {
  [1 3 5] - - - - - - . [6, 1 3] - - - - - - .
}

pattern neon_hook {
  5' . 3' . 1' . 7 . | 1' . 3' . 5' - - .
}

scene intro {
  drums = stop
  bass = bass_line
  chords = pad_chords
  lead = stop
}

scene verse {
  drums = pulse_drums
  bass = bass_line
  chords = pad_chords
  lead = stop
}

scene chorus {
  drums = pulse_drums
  bass = bass_line
  chords = pad_chords
  lead = neon_hook
}

scene outro {
  drums = stop
  bass = stop
  chords = pad_chords
  lead = neon_hook
}

song {
  intro*2
  verse*4
  chorus*4
  outro*2
}
`,
	},
	{
		ID:          "glass-harbor",
		Name:        "Glass Harbor (Ambient Drama 92 BPM)",
		Badge:       "Edition 1 · 3/4 · C Dorian",
		Description: "Cinematic 3/4 waltz cue with gradual track layering and a stepped coda tempo slowdown to 76 BPM.",
		Source: `// Glass Harbor — 3/4 dramatic cue with stepped coda slowdown
title "Glass Harbor"
tempo 92
meter 3/4
key c dorian
seed 1984

track piano piano {}
track bass fm_bass {}
track drums drums {}

pattern harbor_motif {
  step = 1/4
  1 5 3'
}

pattern harbor_bass {
  step = 1/4
  1 . 5,
}

pattern waltz_brush drums {
  bd: X... .... ....
  ch: x... x... x...
}

scene intro {
  piano = harbor_motif
  bass = stop
  drums = stop
}

scene verse {
  piano = harbor_motif
  bass = harbor_bass
  drums = stop
}

scene bridge {
  piano = harbor_motif
  bass = harbor_bass
  drums = waltz_brush
}

scene outro {
  piano = harbor_motif
  bass = stop
  drums = stop
  tempo = 76
}

song {
  intro*4
  verse*4
  bridge*4
  outro*2
}
`,
	},
	{
		ID:          "circuit-finale",
		Name:        "Circuit Finale (Variable Tempo Edition 2)",
		Badge:       "Edition 2 · Arrange · F# Minor",
		Description: "Edition 2 arrangement timeline accelerating from 116 BPM through 128 BPM to a 140 BPM climax with bar markers.",
		Source: `cicada 2
// Circuit Finale — Edition 2 piecewise tempo & stem arrangement
title "Circuit Finale"
tempo 116
meter 4/4
key f# minor
seed 2026

track drums drums {}
track bass fm_bass {}
track chords poly_keys { octave = 3 }
track lead acid { cutoff = 1100Hz }

pattern kick_grid drums {
  bd: X... X... X... X...
  sd: .... X... .... X...
  ch: x.x. x.x. x.x. x.x.
}

pattern sub_drive {
  1 . 1 . 6, . 7, .
}

pattern glass_pad {
  [1 3 5] - - . [6, 1 3] - - .
}

pattern finale_arp {
  1' 3' 5' 1' 7 5 3 2
}

arrange {
  tempo @1.1.1 116
  tempo @5.1.1 128
  tempo @9.1.1 140

  marker intro { at = @1.1.1 }
  place intro_chords chords glass_pad { at = @1.1.1 length = 4bars }
  place intro_bass bass sub_drive { at = @1.1.1 length = 4bars }

  marker build { at = @5.1.1 }
  place build_drums drums kick_grid { at = @5.1.1 length = 4bars }
  place build_bass bass sub_drive { at = @5.1.1 length = 4bars }
  place build_chords chords glass_pad { at = @5.1.1 length = 4bars }

  marker chorus { at = @9.1.1 }
  place chorus_drums drums kick_grid { at = @9.1.1 length = 4bars }
  place chorus_bass bass sub_drive { at = @9.1.1 length = 4bars }
  place chorus_chords chords glass_pad { at = @9.1.1 length = 4bars }
  place chorus_lead lead finale_arp { at = @9.1.1 length = 4bars }
}
`,
	},
}

// CicadaStarters returns a copy of the built-in starter Cicada scores.
func CicadaStarters() []CicadaStarter {
	out := make([]CicadaStarter, len(cicadaStarterScores))
	copy(out, cicadaStarterScores)
	return out
}

// StarterCicadaScore looks up a built-in starter score by ID (defaulting to the first starter).
func StarterCicadaScore(id string) (CicadaStarter, bool) {
	id = strings.TrimSpace(id)
	for _, s := range cicadaStarterScores {
		if s.ID == id {
			return s, true
		}
	}
	if id == "" && len(cicadaStarterScores) > 0 {
		return cicadaStarterScores[0], true
	}
	return CicadaStarter{}, false
}

// CicadaTokenType classifies lexical spans for zero-inline-style syntax highlighting.
type CicadaTokenType uint8

const (
	CicadaTokPlain CicadaTokenType = iota
	CicadaTokKeyword
	CicadaTokString
	CicadaTokNumber
	CicadaTokComment
	CicadaTokPosition
)

// CicadaHighlightToken is one lexical slice of a source line.
type CicadaHighlightToken struct {
	Type CicadaTokenType
	Text string
}

var cicadaKeywords = map[string]bool{
	"cicada": true, "title": true, "tempo": true, "meter": true, "key": true, "seed": true,
	"instrument": true, "preset": true, "kit": true, "track": true, "phrase": true, "pattern": true,
	"scene": true, "song": true, "arrange": true, "place": true, "marker": true, "automate": true,
	"fx": true, "bus": true, "master": true, "export": true, "asset": true, "clip": true,
	"sampler": true, "live": true, "lfo": true, "envelope": true, "sway": true, "contour": true,
	"mod": true, "midi": true, "import": true, "voice": true, "let": true, "out": true,
	"param": true, "use": true, "send": true, "chain": true, "stop": true, "off": true, "keep": true,
	"drums": true, "acid": true, "notes": true, "performance": true,
	"minor": true, "major": true, "dorian": true, "phrygian": true, "harmonic": true, "pent": true, "mixo": true, "blues": true,
}

// TokenizeCicadaLine splits one line of .cicada text into highlighted token spans.
func TokenizeCicadaLine(line string) []CicadaHighlightToken {
	var out []CicadaHighlightToken
	emit := func(kind CicadaTokenType, text string) {
		if text == "" {
			return
		}
		if len(out) > 0 && out[len(out)-1].Type == kind {
			out[len(out)-1].Text += text
			return
		}
		out = append(out, CicadaHighlightToken{Type: kind, Text: text})
	}
	n := len(line)
	for i := 0; i < n; {
		if i+1 < n && line[i] == '/' && line[i+1] == '/' {
			emit(CicadaTokComment, line[i:])
			break
		}
		if line[i] == '"' {
			j := i + 1
			for j < n {
				if line[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if line[j] == '"' {
					j++
					break
				}
				j++
			}
			emit(CicadaTokString, line[i:j])
			i = j
			continue
		}
		if line[i] == '@' && i+1 < n && isASCIIDigit(line[i+1]) {
			j := i + 1
			for j < n && (isASCIIDigit(line[j]) || line[j] == '.' || line[j] == '/') {
				j++
			}
			emit(CicadaTokPosition, line[i:j])
			i = j
			continue
		}
		if isASCIIDigit(line[i]) || ((line[i] == '-' || line[i] == '+') && i+1 < n && isASCIIDigit(line[i+1]) && (i == 0 || !isIdentChar(line[i-1]))) {
			j := i
			if line[j] == '-' || line[j] == '+' {
				j++
			}
			for j < n && (isASCIIDigit(line[j]) || line[j] == '.' || line[j] == '/' || isASCIIAlpha(line[j]) || line[j] == '%') {
				j++
			}
			emit(CicadaTokNumber, line[i:j])
			i = j
			continue
		}
		if isASCIIAlpha(line[i]) || line[i] == '_' {
			j := i + 1
			for j < n && (isIdentChar(line[j]) || line[j] == '#') {
				j++
			}
			word := line[i:j]
			if cicadaKeywords[word] {
				emit(CicadaTokKeyword, word)
			} else {
				emit(CicadaTokPlain, word)
			}
			i = j
			continue
		}
		_, width := utf8.DecodeRuneInString(line[i:])
		if width < 1 {
			width = 1
		}
		emit(CicadaTokPlain, line[i:i+width])
		i += width
	}
	return out
}

func isASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }
func isASCIIAlpha(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }
func isIdentChar(b byte) bool {
	return isASCIIAlpha(b) || isASCIIDigit(b) || b == '_' || b == '-'
}

type cicadaTokKind uint8

const (
	cTokWord cicadaTokKind = iota
	cTokString
	cTokLBrace
	cTokRBrace
	cTokLBracket
	cTokRBracket
	cTokLParen
	cTokRParen
	cTokEquals
	cTokStar
	cTokSemi
	cTokColon
)

type cicadaLexToken struct {
	Kind cicadaTokKind
	Text string
	Line int
	Col  int
}

func lexCicada(src string) ([]cicadaLexToken, []CicadaDiagnostic) {
	var tokens []cicadaLexToken
	var diags []CicadaDiagnostic
	var braceStack []cicadaLexToken
	line, col := 1, 1
	n := len(src)

	advance := func(count int) {
		for k := 0; k < count && k < len(src); k++ {
			if src[k] == '\n' {
				line++
				col = 1
			} else {
				col++
			}
		}
		src = src[count:]
		n = len(src)
	}

	for n > 0 {
		ch := src[0]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			advance(1)
			continue
		}
		if ch == '/' && n > 1 && src[1] == '/' {
			idx := strings.IndexByte(src, '\n')
			if idx < 0 {
				advance(n)
			} else {
				advance(idx + 1)
			}
			continue
		}
		tLine, tCol := line, col
		switch ch {
		case '{':
			tok := cicadaLexToken{Kind: cTokLBrace, Text: "{", Line: tLine, Col: tCol}
			braceStack = append(braceStack, tok)
			tokens = append(tokens, tok)
			advance(1)
			continue
		case '}':
			if len(braceStack) == 0 {
				diags = append(diags, CicadaDiagnostic{Line: tLine, Column: tCol, Code: "CICADA-SYNTAX", Message: "unexpected closing '}'"})
			} else {
				braceStack = braceStack[:len(braceStack)-1]
			}
			tokens = append(tokens, cicadaLexToken{Kind: cTokRBrace, Text: "}", Line: tLine, Col: tCol})
			advance(1)
			continue
		case '[':
			tokens = append(tokens, cicadaLexToken{Kind: cTokLBracket, Text: "[", Line: tLine, Col: tCol})
			advance(1)
			continue
		case ']':
			tokens = append(tokens, cicadaLexToken{Kind: cTokRBracket, Text: "]", Line: tLine, Col: tCol})
			advance(1)
			continue
		case '(':
			tokens = append(tokens, cicadaLexToken{Kind: cTokLParen, Text: "(", Line: tLine, Col: tCol})
			advance(1)
			continue
		case ')':
			tokens = append(tokens, cicadaLexToken{Kind: cTokRParen, Text: ")", Line: tLine, Col: tCol})
			advance(1)
			continue
		case '=':
			tokens = append(tokens, cicadaLexToken{Kind: cTokEquals, Text: "=", Line: tLine, Col: tCol})
			advance(1)
			continue
		case '*':
			tokens = append(tokens, cicadaLexToken{Kind: cTokStar, Text: "*", Line: tLine, Col: tCol})
			advance(1)
			continue
		case ';':
			tokens = append(tokens, cicadaLexToken{Kind: cTokSemi, Text: ";", Line: tLine, Col: tCol})
			advance(1)
			continue
		case ':':
			tokens = append(tokens, cicadaLexToken{Kind: cTokColon, Text: ":", Line: tLine, Col: tCol})
			advance(1)
			continue
		case '"':
			var b strings.Builder
			j := 1
			closed := false
			for j < n {
				c := src[j]
				if c == '\n' {
					break
				}
				if c == '\\' && j+1 < n {
					j++
					switch src[j] {
					case 'n':
						b.WriteByte('\n')
					case 't':
						b.WriteByte('\t')
					case 'r':
						b.WriteByte('\r')
					case '"', '\\':
						b.WriteByte(src[j])
					default:
						b.WriteByte(src[j])
					}
					j++
					continue
				}
				if c == '"' {
					closed = true
					j++
					break
				}
				b.WriteByte(c)
				j++
			}
			if !closed {
				diags = append(diags, CicadaDiagnostic{Line: tLine, Column: tCol, Code: "CICADA-SYNTAX", Message: "unterminated string literal"})
			}
			tokens = append(tokens, cicadaLexToken{Kind: cTokString, Text: b.String(), Line: tLine, Col: tCol})
			advance(j)
			continue
		}

		// Read a general word/literal token up to delimiter or whitespace.
		j := 0
		for j < n {
			c := src[j]
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' ||
				c == '{' || c == '}' || c == '[' || c == ']' || c == '(' || c == ')' ||
				c == '=' || c == '*' || c == ';' || c == ':' || c == '"' {
				break
			}
			if c == '/' && j+1 < n && src[j+1] == '/' {
				break
			}
			j++
		}
		if j == 0 {
			j = 1
		}
		tokens = append(tokens, cicadaLexToken{Kind: cTokWord, Text: src[:j], Line: tLine, Col: tCol})
		advance(j)
	}

	for _, open := range braceStack {
		diags = append(diags, CicadaDiagnostic{
			Line:    open.Line,
			Column:  open.Col,
			Code:    "CICADA-SYNTAX",
			Message: "unclosed '{' block",
		})
	}
	return tokens, diags
}

var validCicadaModes = map[string]bool{
	"minor":    true,
	"major":    true,
	"dorian":   true,
	"phrygian": true,
	"harmonic": true,
	"pent":     true,
	"mixo":     true,
	"blues":    true,
}

var validCicadaRoots = map[string]int{
	"c": 0, "c#": 1, "db": 1,
	"d": 2, "d#": 3, "eb": 3,
	"e": 4, "fb": 4, "e#": 5,
	"f": 5, "f#": 6, "gb": 6,
	"g": 7, "g#": 8, "ab": 8,
	"a": 9, "a#": 10, "bb": 10,
	"b": 11, "cb": 11,
}

type rawSongEntry struct {
	Scene string
	Bars  int
	Line  int
}

type rawPlaceEntry struct {
	Name    string
	Track   string
	Content string
	At      string
	Length  string
	AtLine  int
	LenLine int
	Line    int
}

type rawMarkerEntry struct {
	Name string
	At   string
	Line int
}

type rawArrangeTempo struct {
	Pos  string
	BPM  string
	Line int
}

// ParseCicadaScore parses and validates a Cicada edition 1 or edition 2 score,
// computing exact bar/beat/tick -> seconds sections and cues across tempo steps.
func ParseCicadaScore(source string) (*CicadaScore, error) {
	if !utf8.ValidString(source) {
		return nil, &CicadaParseError{Diagnostics: []CicadaDiagnostic{{Line: 1, Code: "CICADA-SYNTAX", Message: "score must be valid UTF-8"}}}
	}
	if len(source) > cicadaMaxScoreBytes {
		return nil, &CicadaParseError{Diagnostics: []CicadaDiagnostic{{Line: 1, Code: "CICADA-LIMIT", Message: "score exceeds 128 KiB limit"}}}
	}
	if strings.TrimSpace(source) == "" {
		return nil, &CicadaParseError{Diagnostics: []CicadaDiagnostic{{Line: 1, Code: "CICADA-SYNTAX", Message: "enter a Cicada score before syncing or rendering"}}}
	}

	tokens, diags := lexCicada(source)
	if len(diags) > 0 {
		return nil, &CicadaParseError{Diagnostics: diags}
	}

	score := &CicadaScore{
		Edition:    1,
		TempoBPM:   cicadaDefaultTempo,
		MeterBeats: 4,
		MeterUnit:  4,
		KeyRoot:    "a",
		KeyMode:    "minor",
		Seed:       0,
		Patterns:   map[string]CicadaPattern{},
		Scenes:     map[string]CicadaScene{},
	}

	trackSet := map[string]CicadaTrack{}
	var songEntries []rawSongEntry
	var hasSong, hasArrange bool
	var arrangeLine int
	var songLine int
	var arrangeTempos []rawArrangeTempo
	var arrangePlaces []rawPlaceEntry
	var arrangeMarkers []rawMarkerEntry

	addDiag := func(line int, code, msg string) {
		diags = append(diags, CicadaDiagnostic{Line: line, Code: code, Message: msg})
	}

	pos := 0
	peek := func(offset int) (cicadaLexToken, bool) {
		if pos+offset < 0 || pos+offset >= len(tokens) {
			return cicadaLexToken{}, false
		}
		return tokens[pos+offset], true
	}
	skipBlock := func() {
		if t, ok := peek(0); ok && t.Kind == cTokLBrace {
			depth := 1
			pos++
			for pos < len(tokens) && depth > 0 {
				switch tokens[pos].Kind {
				case cTokLBrace:
					depth++
				case cTokRBrace:
					depth--
				}
				pos++
			}
		}
	}
	skipUntilBraceAndConsume := func() {
		for pos < len(tokens) && tokens[pos].Kind != cTokLBrace {
			pos++
		}
		skipBlock()
	}

	// Optional leading `cicada <edition>` header.
	if t, ok := peek(0); ok && t.Kind == cTokWord && t.Text == "cicada" {
		pos++
		verTok, ok := peek(0)
		if !ok || verTok.Kind != cTokWord {
			addDiag(t.Line, "CICADA-VERSION", "expected edition number after 'cicada' (1 or 2)")
		} else {
			pos++
			ver, err := strconv.Atoi(verTok.Text)
			if err != nil || (ver != 1 && ver != 2) {
				addDiag(verTok.Line, "CICADA-VERSION", fmt.Sprintf("unsupported Cicada edition %q (expected 1 or 2)", verTok.Text))
			} else {
				score.Edition = ver
			}
		}
	}

	for pos < len(tokens) {
		tok := tokens[pos]
		if tok.Kind == cTokSemi {
			pos++
			continue
		}
		if tok.Kind != cTokWord {
			addDiag(tok.Line, "CICADA-SYNTAX", fmt.Sprintf("unexpected token %q at top level", tok.Text))
			pos++
			continue
		}

		switch tok.Text {
		case "cicada":
			addDiag(tok.Line, "CICADA-VERSION", "'cicada' edition directive must appear first in the score")
			pos += 2

		case "title":
			pos++
			strTok, ok := peek(0)
			if !ok || strTok.Kind != cTokString {
				addDiag(tok.Line, "CICADA-SYNTAX", "expected quoted string after 'title'")
				continue
			}
			pos++
			if utf8.RuneCountInString(strTok.Text) > 120 {
				addDiag(strTok.Line, "CICADA-LIMIT", "title exceeds 120 characters")
			}
			score.Title = strTok.Text

		case "tempo":
			pos++
			valTok, ok := peek(0)
			if !ok || valTok.Kind != cTokWord {
				addDiag(tok.Line, "CICADA-PARAM", "expected BPM number after 'tempo'")
				continue
			}
			pos++
			bpm, err := parseCicadaBPM(valTok.Text)
			if err != nil {
				addDiag(valTok.Line, "CICADA-PARAM", err.Error())
			} else {
				score.TempoBPM = bpm
			}

		case "meter":
			pos++
			valTok, ok := peek(0)
			if !ok || valTok.Kind != cTokWord {
				addDiag(tok.Line, "CICADA-PARAM", "expected time signature N/D after 'meter'")
				continue
			}
			pos++
			beats, unit, err := parseCicadaMeter(valTok.Text)
			if err != nil {
				addDiag(valTok.Line, "CICADA-PARAM", err.Error())
			} else {
				score.MeterBeats = beats
				score.MeterUnit = unit
			}
			// Optional beat_groups e.g. 2+2+3
			if next, ok := peek(0); ok && next.Kind == cTokWord && strings.Contains(next.Text, "+") && isASCIIDigit(next.Text[0]) {
				pos++
			}

		case "key":
			pos++
			rootTok, ok1 := peek(0)
			modeTok, ok2 := peek(1)
			if !ok1 || !ok2 || rootTok.Kind != cTokWord || modeTok.Kind != cTokWord {
				addDiag(tok.Line, "CICADA-KEY", "expected 'key <root> <mode>' (for example 'key a minor')")
				continue
			}
			pos += 2
			root := strings.ToLower(rootTok.Text)
			mode := strings.ToLower(modeTok.Text)
			if _, ok := validCicadaRoots[root]; !ok {
				addDiag(rootTok.Line, "CICADA-KEY", fmt.Sprintf("unknown key root %q", rootTok.Text))
			} else if !validCicadaModes[mode] {
				addDiag(modeTok.Line, "CICADA-KEY", fmt.Sprintf("unknown scale mode %q", modeTok.Text))
			} else {
				score.KeyRoot = root
				score.KeyMode = mode
			}

		case "seed":
			pos++
			seedTok, ok := peek(0)
			if !ok || seedTok.Kind != cTokWord {
				addDiag(tok.Line, "CICADA-SEED", "expected unsigned integer after 'seed'")
				continue
			}
			pos++
			v, err := strconv.ParseUint(seedTok.Text, 10, 32)
			if err != nil {
				addDiag(seedTok.Line, "CICADA-SEED", fmt.Sprintf("invalid seed %q (expected 0..4294967295)", seedTok.Text))
			} else {
				score.Seed = uint32(v)
			}

		case "import":
			pos++
			if s, ok := peek(0); ok && s.Kind == cTokString {
				pos++
			}

		case "track":
			pos++
			nameTok, ok1 := peek(0)
			voiceTok, ok2 := peek(1)
			if !ok1 || !ok2 || nameTok.Kind != cTokWord || voiceTok.Kind != cTokWord {
				addDiag(tok.Line, "CICADA-SYNTAX", "expected 'track <name> <voice> { ... }'")
				skipUntilBraceAndConsume()
				continue
			}
			pos += 2
			if _, dup := trackSet[nameTok.Text]; dup {
				addDiag(nameTok.Line, "CICADA-DUPLICATE", fmt.Sprintf("duplicate track %q", nameTok.Text))
			} else {
				tr := CicadaTrack{Name: nameTok.Text, Voice: voiceTok.Text, Line: nameTok.Line}
				trackSet[tr.Name] = tr
				score.Tracks = append(score.Tracks, tr)
			}
			skipUntilBraceAndConsume()

		case "pattern":
			pos++
			nameTok, ok := peek(0)
			if !ok || nameTok.Kind != cTokWord {
				addDiag(tok.Line, "CICADA-SYNTAX", "expected pattern name after 'pattern'")
				skipUntilBraceAndConsume()
				continue
			}
			pos++
			kind := "notes"
			if next, ok := peek(0); ok && next.Kind == cTokWord && (next.Text == "drums" || next.Text == "acid" || next.Text == "notes" || next.Text == "performance") {
				kind = next.Text
				pos++
			}
			score.Patterns[nameTok.Text] = CicadaPattern{Name: nameTok.Text, Kind: kind, Line: nameTok.Line}
			skipUntilBraceAndConsume()

		case "scene":
			pos++
			nameTok, ok := peek(0)
			if !ok || nameTok.Kind != cTokWord {
				addDiag(tok.Line, "CICADA-SYNTAX", "expected scene name after 'scene'")
				skipUntilBraceAndConsume()
				continue
			}
			pos++
			if _, dup := score.Scenes[nameTok.Text]; dup {
				addDiag(nameTok.Line, "CICADA-DUPLICATE", fmt.Sprintf("duplicate scene %q", nameTok.Text))
			}
			lb, ok := peek(0)
			if !ok || lb.Kind != cTokLBrace {
				addDiag(nameTok.Line, "CICADA-SYNTAX", fmt.Sprintf("expected '{' after scene %s", nameTok.Text))
				continue
			}
			pos++
			sc := CicadaScene{
				Name:          nameTok.Text,
				TrackBindings: map[string]string{},
				Disabled:      map[string]bool{},
				Line:          nameTok.Line,
			}
			for pos < len(tokens) && tokens[pos].Kind != cTokRBrace {
				if tokens[pos].Kind == cTokSemi {
					pos++
					continue
				}
				lhs := tokens[pos]
				if lhs.Kind != cTokWord {
					addDiag(lhs.Line, "CICADA-SYNTAX", fmt.Sprintf("expected scene target inside scene %s", sc.Name))
					pos++
					continue
				}
				pos++
				eq, ok := peek(0)
				if !ok || eq.Kind != cTokEquals {
					addDiag(lhs.Line, "CICADA-SYNTAX", fmt.Sprintf("expected '=' after %q in scene %s", lhs.Text, sc.Name))
					continue
				}
				pos++
				rhs, ok := peek(0)
				if !ok || (rhs.Kind != cTokWord && rhs.Kind != cTokString) {
					addDiag(lhs.Line, "CICADA-SYNTAX", fmt.Sprintf("expected value after '=' for %q in scene %s", lhs.Text, sc.Name))
					continue
				}
				pos++
				if lhs.Text == "tempo" && rhs.Kind == cTokWord && len(rhs.Text) > 0 && (isASCIIDigit(rhs.Text[0]) || rhs.Text[0] == '-') {
					bpm, err := parseCicadaBPM(rhs.Text)
					if err != nil {
						addDiag(rhs.Line, "CICADA-UNIT", err.Error())
					} else {
						v := bpm
						sc.SceneTempo = &v
					}
					continue
				}
				if strings.Contains(lhs.Text, ".") {
					parts := strings.SplitN(lhs.Text, ".", 2)
					if parts[1] == "level" && (rhs.Text == "off" || rhs.Text == "stop") {
						sc.Disabled[parts[0]] = true
					}
					continue
				}
				sc.TrackBindings[lhs.Text] = rhs.Text
			}
			if pos < len(tokens) && tokens[pos].Kind == cTokRBrace {
				pos++
			}
			active := 0
			for trName, patName := range sc.TrackBindings {
				if patName != "off" && patName != "stop" && patName != "keep" && !sc.Disabled[trName] {
					active++
				}
			}
			sc.ActiveTracks = active
			score.Scenes[sc.Name] = sc

		case "song":
			if hasSong || hasArrange {
				addDiag(tok.Line, "CICADA-DUPLICATE", "score may contain only one 'song' or 'arrange' block")
			}
			hasSong = true
			songLine = tok.Line
			pos++
			lb, ok := peek(0)
			if !ok || lb.Kind != cTokLBrace {
				addDiag(tok.Line, "CICADA-SYNTAX", "expected '{' after 'song'")
				continue
			}
			pos++
			for pos < len(tokens) && tokens[pos].Kind != cTokRBrace {
				if tokens[pos].Kind == cTokSemi {
					pos++
					continue
				}
				entryTok := tokens[pos]
				if entryTok.Kind != cTokWord {
					addDiag(entryTok.Line, "CICADA-SYNTAX", fmt.Sprintf("expected scene name in song, got %q", entryTok.Text))
					pos++
					continue
				}
				pos++
				bars := 1
				if star, ok := peek(0); ok && star.Kind == cTokStar {
					pos++
					countTok, ok := peek(0)
					if !ok || countTok.Kind != cTokWord {
						addDiag(star.Line, "CICADA-SYNTAX", fmt.Sprintf("expected bar count after '%s*'", entryTok.Text))
						continue
					}
					pos++
					n, err := strconv.Atoi(countTok.Text)
					if err != nil || n < 1 || n > 999 {
						addDiag(countTok.Line, "CICADA-LIMIT", fmt.Sprintf("song bar count %q must be 1..999", countTok.Text))
						continue
					}
					bars = n
				}
				songEntries = append(songEntries, rawSongEntry{Scene: entryTok.Text, Bars: bars, Line: entryTok.Line})
			}
			if pos < len(tokens) && tokens[pos].Kind == cTokRBrace {
				pos++
			}

		case "arrange":
			if hasSong || hasArrange {
				addDiag(tok.Line, "CICADA-DUPLICATE", "score may contain only one 'song' or 'arrange' block")
			}
			hasArrange = true
			arrangeLine = tok.Line
			pos++
			lb, ok := peek(0)
			if !ok || lb.Kind != cTokLBrace {
				addDiag(tok.Line, "CICADA-SYNTAX", "expected '{' after 'arrange'")
				continue
			}
			pos++
			for pos < len(tokens) && tokens[pos].Kind != cTokRBrace {
				if tokens[pos].Kind == cTokSemi {
					pos++
					continue
				}
				item := tokens[pos]
				if item.Kind != cTokWord {
					addDiag(item.Line, "CICADA-SYNTAX", fmt.Sprintf("unexpected token %q inside arrange", item.Text))
					pos++
					continue
				}
				switch item.Text {
				case "tempo":
					pos++
					posTok, ok1 := peek(0)
					bpmTok, ok2 := peek(1)
					if !ok1 || !ok2 || posTok.Kind != cTokWord || bpmTok.Kind != cTokWord {
						addDiag(item.Line, "CICADA-SYNTAX", "expected 'tempo @bar.beat.step <bpm>' inside arrange")
						continue
					}
					pos += 2
					arrangeTempos = append(arrangeTempos, rawArrangeTempo{Pos: posTok.Text, BPM: bpmTok.Text, Line: item.Line})

				case "place":
					pos++
					pl := rawPlaceEntry{Line: item.Line, AtLine: item.Line, LenLine: item.Line}
					// Collect 2 or 3 leading identifiers (name, track, [content]) before '{' or 'key=val'.
					var names []cicadaLexToken
					for len(names) < 3 {
						nt, ok := peek(0)
						if !ok || nt.Kind != cTokWord {
							break
						}
						if next, okEq := peek(1); okEq && next.Kind == cTokEquals {
							break
						}
						names = append(names, nt)
						pos++
					}
					if len(names) < 2 {
						addDiag(item.Line, "CICADA-SYNTAX", "expected 'place <name> <track> [<pattern>] { at = @... length = ... }'")
						continue
					}
					pl.Name = names[0].Text
					pl.Track = names[1].Text
					if len(names) >= 3 {
						pl.Content = names[2].Text
					}
					parseKV := func() {
						kTok := tokens[pos]
						pos++
						if eq, ok := peek(0); ok && eq.Kind == cTokEquals {
							pos++
						}
						vTok, ok := peek(0)
						if !ok || (vTok.Kind != cTokWord && vTok.Kind != cTokString) {
							addDiag(kTok.Line, "CICADA-SYNTAX", fmt.Sprintf("expected value for %q in place %s", kTok.Text, pl.Name))
							return
						}
						pos++
						switch kTok.Text {
						case "at":
							pl.At = vTok.Text
							pl.AtLine = vTok.Line
						case "length":
							pl.Length = vTok.Text
							pl.LenLine = vTok.Line
						}
					}
					if brace, ok := peek(0); ok && brace.Kind == cTokLBrace {
						pos++
						for pos < len(tokens) && tokens[pos].Kind != cTokRBrace {
							if tokens[pos].Kind == cTokSemi {
								pos++
								continue
							}
							if tokens[pos].Kind != cTokWord {
								pos++
								continue
							}
							parseKV()
						}
						if pos < len(tokens) && tokens[pos].Kind == cTokRBrace {
							pos++
						}
					} else {
						for pos < len(tokens) {
							nt := tokens[pos]
							if nt.Kind == cTokSemi || nt.Kind == cTokRBrace {
								break
							}
							if nt.Kind == cTokWord && (nt.Text == "place" || nt.Text == "tempo" || nt.Text == "marker") {
								if next, okEq := peek(1); !okEq || next.Kind != cTokEquals {
									break
								}
							}
							if nt.Kind != cTokWord {
								pos++
								continue
							}
							parseKV()
						}
					}
					arrangePlaces = append(arrangePlaces, pl)

				case "marker":
					pos++
					nameTok, ok := peek(0)
					if !ok || nameTok.Kind != cTokWord {
						addDiag(item.Line, "CICADA-SYNTAX", "expected marker name after 'marker'")
						continue
					}
					pos++
					mk := rawMarkerEntry{Name: nameTok.Text, Line: nameTok.Line}
					if brace, ok := peek(0); ok && brace.Kind == cTokLBrace {
						pos++
						for pos < len(tokens) && tokens[pos].Kind != cTokRBrace {
							if tokens[pos].Kind == cTokSemi {
								pos++
								continue
							}
							if tokens[pos].Kind == cTokWord && tokens[pos].Text == "at" {
								pos++
								if eq, ok := peek(0); ok && eq.Kind == cTokEquals {
									pos++
								}
								if vTok, ok := peek(0); ok && vTok.Kind == cTokWord {
									mk.At = vTok.Text
									pos++
								}
								continue
							}
							pos++
						}
						if pos < len(tokens) && tokens[pos].Kind == cTokRBrace {
							pos++
						}
					} else {
						for pos < len(tokens) && tokens[pos].Kind == cTokWord && tokens[pos].Text == "at" {
							pos++
							if eq, ok := peek(0); ok && eq.Kind == cTokEquals {
								pos++
							}
							if vTok, ok := peek(0); ok && vTok.Kind == cTokWord {
								mk.At = vTok.Text
								pos++
							}
						}
					}
					arrangeMarkers = append(arrangeMarkers, mk)

				default:
					addDiag(item.Line, "CICADA-SYNTAX", fmt.Sprintf("unknown arrange statement %q", item.Text))
					pos++
				}
			}
			if pos < len(tokens) && tokens[pos].Kind == cTokRBrace {
				pos++
			}

		case "instrument", "preset", "kit", "phrase", "automate", "fx", "bus", "master", "export",
			"asset", "clip", "sampler", "live", "lfo", "envelope", "sway", "contour", "midi":
			pos++
			skipUntilBraceAndConsume()

		case "mod":
			pos++
			for pos < len(tokens) {
				if tokens[pos].Kind == cTokSemi {
					pos++
					break
				}
				if tokens[pos].Kind == cTokWord && isTopLevelCicadaKeyword(tokens[pos].Text) {
					break
				}
				pos++
			}

		default:
			addDiag(tok.Line, "CICADA-SYNTAX", fmt.Sprintf("unknown declaration %q", tok.Text))
			pos++
		}
	}

	if len(diags) > 0 {
		return nil, &CicadaParseError{Diagnostics: diags}
	}
	if !hasSong && !hasArrange {
		return nil, &CicadaParseError{Diagnostics: []CicadaDiagnostic{{
			Line:    1,
			Code:    "CICADA-LIMIT",
			Message: "score must include a 'song { ... }' or 'arrange { ... }' block",
		}}}
	}

	beatTicks := cicadaTicksPerWhole / int64(score.MeterUnit)
	barTicks := int64(score.MeterBeats) * beatTicks

	if hasSong {
		if len(songEntries) == 0 {
			return nil, &CicadaParseError{Diagnostics: []CicadaDiagnostic{{
				Line:    songLine,
				Code:    "CICADA-LIMIT",
				Message: "song block must list at least one scene",
			}}}
		}
		score.ArrangementMode = "song"
		buildSongTimeline(score, songEntries, trackSet, barTicks, &diags)
	} else {
		if len(arrangePlaces) == 0 {
			return nil, &CicadaParseError{Diagnostics: []CicadaDiagnostic{{
				Line:    arrangeLine,
				Code:    "CICADA-LIMIT",
				Message: "arrange block must contain at least one 'place' entry",
			}}}
		}
		score.ArrangementMode = "arrange"
		buildArrangeTimeline(score, arrangeTempos, arrangePlaces, arrangeMarkers, trackSet, barTicks, beatTicks, &diags)
	}

	if len(diags) > 0 {
		return nil, &CicadaParseError{Diagnostics: diags}
	}
	return score, nil
}

func isTopLevelCicadaKeyword(s string) bool {
	switch s {
	case "title", "tempo", "meter", "key", "seed", "instrument", "preset", "kit", "track",
		"phrase", "pattern", "scene", "song", "arrange", "automate", "fx", "bus", "master",
		"export", "asset", "clip", "sampler", "live", "lfo", "envelope", "sway", "contour", "mod", "midi":
		return true
	}
	return false
}

func parseCicadaBPM(raw string) (float64, error) {
	if raw == "" {
		return 0, fmt.Errorf("missing tempo value")
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if !isASCIIDigit(c) && c != '.' && c != '-' {
			return 0, fmt.Errorf("tempo %q must be a plain BPM number without a unit suffix", raw)
		}
	}
	if dot := strings.IndexByte(raw, '.'); dot >= 0 && len(raw)-dot-1 > 3 {
		return 0, fmt.Errorf("tempo %q supports at most 3 decimal places", raw)
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < cicadaMinTempo || v > cicadaMaxTempo {
		return 0, fmt.Errorf("tempo %q must be between 20 and 300 BPM", raw)
	}
	return math.Round(v*1000) / 1000, nil
}

func parseCicadaMeter(raw string) (int, int, error) {
	parts := strings.Split(raw, "/")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("meter %q must have form N/D (for example 4/4, 3/4, or 6/8)", raw)
	}
	beats, err1 := strconv.Atoi(parts[0])
	unit, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || beats < 1 || beats > 32 || (unit != 2 && unit != 4 && unit != 8 && unit != 16) {
		return 0, 0, fmt.Errorf("meter %q must have numerator 1..32 and denominator 2, 4, 8, or 16", raw)
	}
	if int64(beats)*(cicadaTicksPerWhole/int64(unit)) > cicadaMaxBarTicks {
		return 0, 0, fmt.Errorf("meter %q exceeds maximum bar length", raw)
	}
	return beats, unit, nil
}

func parseCicadaPosition(raw string, meterBeats int, beatTicks, barTicks int64) (tick int64, bar, beat, step int, err error) {
	if !strings.HasPrefix(raw, "@") {
		return 0, 0, 0, 0, fmt.Errorf("position %q must start with '@' (expected @bar.beat.step)", raw)
	}
	parts := strings.Split(raw[1:], ".")
	if len(parts) != 3 {
		return 0, 0, 0, 0, fmt.Errorf("position %q must have 3 parts (@bar.beat.step)", raw)
	}
	b, e1 := strconv.Atoi(parts[0])
	bt, e2 := strconv.Atoi(parts[1])
	st, e3 := strconv.Atoi(parts[2])
	if e1 != nil || e2 != nil || e3 != nil || b < 1 || bt < 1 || st < 1 {
		return 0, 0, 0, 0, fmt.Errorf("invalid musical position %q", raw)
	}
	stepsPerBeat := int(beatTicks / cicadaTicksPerStep)
	if stepsPerBeat < 1 {
		stepsPerBeat = 1
	}
	if bt > meterBeats {
		return 0, 0, 0, 0, fmt.Errorf("position %s beat %d exceeds %d beats per bar", raw, bt, meterBeats)
	}
	// Accept either 1..stepsPerBeat (Cicada @bar.beat.step) or tick-offset syntax if within beatTicks.
	var stepOffset int64
	if st <= stepsPerBeat {
		stepOffset = int64(st-1) * cicadaTicksPerStep
	} else if int64(st) < beatTicks {
		stepOffset = int64(st - 1)
	} else {
		return 0, 0, 0, 0, fmt.Errorf("position %s step %d is outside beat (1..%d)", raw, st, stepsPerBeat)
	}
	t := int64(b-1)*barTicks + int64(bt-1)*beatTicks + stepOffset
	return t, b, bt, st, nil
}

func parseCicadaDurationTicks(raw string, barTicks int64) (int64, error) {
	var mult int64 = 1
	numStr := raw
	switch {
	case strings.HasSuffix(raw, "ticks"):
		numStr = strings.TrimSuffix(raw, "ticks")
	case strings.HasSuffix(raw, "bars"):
		numStr = strings.TrimSuffix(raw, "bars")
		mult = barTicks
	case strings.HasSuffix(raw, "bar"):
		numStr = strings.TrimSuffix(raw, "bar")
		mult = barTicks
	case strings.Contains(raw, "/"):
		mult = cicadaTicksPerWhole
	default:
		return 0, fmt.Errorf("duration %q must specify bars, ticks, or a note division (for example 4bars or 1920ticks)", raw)
	}
	r, ok := new(big.Rat).SetString(numStr)
	if !ok {
		return 0, fmt.Errorf("invalid duration %q", raw)
	}
	r.Mul(r, big.NewRat(mult, 1))
	if !r.IsInt() || !r.Num().IsInt64() || r.Sign() <= 0 {
		return 0, fmt.Errorf("duration %q must resolve to a positive integer number of ticks", raw)
	}
	return r.Num().Int64(), nil
}

func ticksToSeconds(tempoMilli int64, steps []CicadaTempoStep, endTick int64) float64 {
	if endTick <= 0 || tempoMilli <= 0 {
		return 0
	}
	var from int64
	current := tempoMilli
	var sec float64
	for _, st := range steps {
		if st.Tick >= endTick {
			break
		}
		if st.Tick > from {
			sec += float64(st.Tick-from) * 60000.0 / float64(current*cicadaPPQ)
			from = st.Tick
		}
		current = st.BPMMilli
	}
	sec += float64(endTick-from) * 60000.0 / float64(current*cicadaPPQ)
	return sec
}

func tempoAtTick(defaultBPM float64, steps []CicadaTempoStep, tick int64) float64 {
	cur := defaultBPM
	for _, st := range steps {
		if st.Tick <= tick {
			cur = st.BPM
		} else {
			break
		}
	}
	return cur
}

func isDrumTrack(tr CicadaTrack, pat CicadaPattern) bool {
	v := strings.ToLower(tr.Voice)
	n := strings.ToLower(tr.Name)
	return v == "drums" || strings.Contains(v, "kit") || strings.HasPrefix(v, "model_") ||
		pat.Kind == "drums" || strings.Contains(n, "drum") || n == "kit" || n == "beat"
}

func buildSongTimeline(score *CicadaScore, entries []rawSongEntry, trackSet map[string]CicadaTrack, barTicks int64, diags *[]CicadaDiagnostic) {
	// Validate scene references first.
	for _, entry := range entries {
		if _, ok := score.Scenes[entry.Scene]; !ok {
			*diags = append(*diags, CicadaDiagnostic{
				Line:    entry.Line,
				Code:    "CICADA-REFERENCE",
				Message: fmt.Sprintf("song references unknown scene %q", entry.Scene),
			})
		}
	}
	if len(*diags) > 0 {
		return
	}

	defaultMilli := int64(math.Round(score.TempoBPM * 1000))
	curBPM := score.TempoBPM
	score.TempoChanges = []CicadaTempoStep{{
		Bar: 1, Beat: 1, Step: 1, Tick: 0,
		BPM: score.TempoBPM, BPMMilli: defaultMilli, Seconds: 0, Line: 1,
	}}

	// Track carry-forward state across scenes in song order.
	activeBindings := map[string]string{}
	disabledTracks := map[string]bool{}
	totalDeclared := max(1, len(score.Tracks))

	// Count scene occurrences so repeated scenes receive clean distinct labels ("Verse 1", "Verse 2").
	baseCounts := map[string]int{}
	for _, e := range entries {
		baseCounts[humanizeCicadaName(e.Scene)]++
	}
	baseSeen := map[string]int{}
	usedLabels := map[string]bool{}

	curBar := 1
	var curTick int64
	for idx, entry := range entries {
		sc := score.Scenes[entry.Scene]
		startTick := curTick
		endTick := startTick + int64(entry.Bars)*barTicks

		if sc.SceneTempo != nil && *sc.SceneTempo != curBPM {
			curBPM = *sc.SceneTempo
			milli := int64(math.Round(curBPM * 1000))
			if startTick == 0 {
				score.TempoChanges[0].BPM = curBPM
				score.TempoChanges[0].BPMMilli = milli
				score.TempoChanges[0].Line = sc.Line
			} else {
				score.TempoChanges = append(score.TempoChanges, CicadaTempoStep{
					Bar:      curBar,
					Beat:     1,
					Step:     1,
					Tick:     startTick,
					BPM:      curBPM,
					BPMMilli: milli,
					Seconds:  roundCicadaSec(ticksToSeconds(defaultMilli, score.TempoChanges, startTick)),
					Line:     sc.Line,
				})
			}
		}

		for trName, dis := range sc.Disabled {
			if dis {
				disabledTracks[trName] = true
			}
		}
		for trName, patName := range sc.TrackBindings {
			switch patName {
			case "off", "stop":
				delete(activeBindings, trName)
			case "keep":
				// Retain previous binding.
			default:
				activeBindings[trName] = patName
				delete(disabledTracks, trName)
			}
		}

		activeCount := 0
		hasDrums := false
		for trName, patName := range activeBindings {
			if disabledTracks[trName] {
				continue
			}
			activeCount++
			if isDrumTrack(trackSet[trName], score.Patterns[patName]) {
				hasDrums = true
			}
		}
		intensity := clampCicadaIntensity(activeCount, totalDeclared)

		startSec := ticksToSeconds(defaultMilli, score.TempoChanges, startTick)
		endSec := ticksToSeconds(defaultMilli, score.TempoChanges, endTick)

		base := humanizeCicadaName(entry.Scene)
		baseSeen[base]++
		label := base
		if baseCounts[base] > 1 && !endsWithDigits(base) {
			label = fmt.Sprintf("%s %d", base, baseSeen[base])
		}
		label = uniqueSectionLabel(label, usedLabels)

		sec := CicadaSection{
			Index:        idx + 1,
			Scene:        entry.Scene,
			Label:        label,
			Kind:         inferCicadaSectionKind(entry.Scene),
			BarStart:     curBar,
			BarCount:     entry.Bars,
			StartTick:    startTick,
			EndTick:      endTick,
			StartSeconds: roundCicadaSec(startSec),
			EndSeconds:   roundCicadaSec(endSec),
			Duration:     roundCicadaSec(endSec - startSec),
			BPM:          curBPM,
			EndBPM:       curBPM,
			ActiveTracks: activeCount,
			Intensity:    intensity,
			HasDrums:     hasDrums,
			Note:         fmt.Sprintf("Cicada scene %q · bars %d–%d (%d bars) · %.3g BPM · %d active tracks.", entry.Scene, curBar, curBar+entry.Bars-1, entry.Bars, curBPM, activeCount),
		}
		score.Sections = append(score.Sections, sec)

		endCopy := sec.EndSeconds
		score.Cues = append(score.Cues, CicadaCue{
			Label:        fmt.Sprintf("%s (Bar %d · %.3g BPM)", sec.Label, curBar, curBPM),
			StartSeconds: sec.StartSeconds,
			EndSeconds:   &endCopy,
			Bar:          curBar,
			Beat:         1,
			Kind:         "section",
		})

		curBar += entry.Bars
		curTick = endTick
	}

	score.TotalBars = curBar - 1
	score.TotalTicks = curTick
	score.DurationSeconds = roundCicadaSec(ticksToSeconds(defaultMilli, score.TempoChanges, curTick))
}

type resolvedPlacement struct {
	Name      string
	Track     string
	Content   string
	StartTick int64
	EndTick   int64
	BarStart  int
	Line      int
}

type resolvedMarker struct {
	Name string
	Tick int64
	Bar  int
	Beat int
	Line int
}

func buildArrangeTimeline(
	score *CicadaScore,
	rawTempos []rawArrangeTempo,
	rawPlaces []rawPlaceEntry,
	rawMarkers []rawMarkerEntry,
	trackSet map[string]CicadaTrack,
	barTicks, beatTicks int64,
	diags *[]CicadaDiagnostic,
) {
	defaultMilli := int64(math.Round(score.TempoBPM * 1000))
	var steps []CicadaTempoStep
	prevTick := int64(-1)
	for _, rt := range rawTempos {
		tick, bar, beat, step, err := parseCicadaPosition(rt.Pos, score.MeterBeats, beatTicks, barTicks)
		if err != nil {
			*diags = append(*diags, CicadaDiagnostic{Line: rt.Line, Code: "CICADA-PARAM", Message: err.Error()})
			continue
		}
		bpm, err := parseCicadaBPM(rt.BPM)
		if err != nil {
			*diags = append(*diags, CicadaDiagnostic{Line: rt.Line, Code: "CICADA-PARAM", Message: err.Error()})
			continue
		}
		if tick <= prevTick {
			*diags = append(*diags, CicadaDiagnostic{Line: rt.Line, Code: "CICADA-PARAM", Message: "arrange tempo steps must be in strictly increasing position order"})
			continue
		}
		prevTick = tick
		steps = append(steps, CicadaTempoStep{
			Bar: bar, Beat: beat, Step: step, Tick: tick,
			BPM: bpm, BPMMilli: int64(math.Round(bpm * 1000)), Line: rt.Line,
		})
	}

	var places []resolvedPlacement
	var maxEndTick int64
	for _, rp := range rawPlaces {
		if rp.At == "" {
			*diags = append(*diags, CicadaDiagnostic{Line: rp.Line, Code: "CICADA-PARAM", Message: fmt.Sprintf("placement %q is missing 'at = @bar.beat.step'", rp.Name)})
			continue
		}
		if rp.Length == "" {
			*diags = append(*diags, CicadaDiagnostic{Line: rp.Line, Code: "CICADA-PARAM", Message: fmt.Sprintf("placement %q is missing 'length = ...'", rp.Name)})
			continue
		}
		atTick, bar, _, _, err := parseCicadaPosition(rp.At, score.MeterBeats, beatTicks, barTicks)
		if err != nil {
			*diags = append(*diags, CicadaDiagnostic{Line: rp.AtLine, Code: "CICADA-PARAM", Message: err.Error()})
			continue
		}
		durTicks, err := parseCicadaDurationTicks(rp.Length, barTicks)
		if err != nil {
			*diags = append(*diags, CicadaDiagnostic{Line: rp.LenLine, Code: "CICADA-PARAM", Message: err.Error()})
			continue
		}
		endTick := atTick + durTicks
		if endTick > maxEndTick {
			maxEndTick = endTick
		}
		places = append(places, resolvedPlacement{
			Name:      rp.Name,
			Track:     rp.Track,
			Content:   rp.Content,
			StartTick: atTick,
			EndTick:   endTick,
			BarStart:  bar,
			Line:      rp.Line,
		})
	}

	var markers []resolvedMarker
	for _, rm := range rawMarkers {
		if rm.At == "" {
			*diags = append(*diags, CicadaDiagnostic{Line: rm.Line, Code: "CICADA-PARAM", Message: fmt.Sprintf("marker %q is missing 'at = @bar.beat.step'", rm.Name)})
			continue
		}
		tick, bar, beat, _, err := parseCicadaPosition(rm.At, score.MeterBeats, beatTicks, barTicks)
		if err != nil {
			*diags = append(*diags, CicadaDiagnostic{Line: rm.Line, Code: "CICADA-PARAM", Message: err.Error()})
			continue
		}
		markers = append(markers, resolvedMarker{Name: rm.Name, Tick: tick, Bar: bar, Beat: beat, Line: rm.Line})
	}

	if len(*diags) > 0 {
		return
	}

	// Whole-bar export length convention (matches Cicada arrangement.md: a partial final bar is included).
	totalBars := int((maxEndTick + barTicks - 1) / barTicks)
	if totalBars < 1 {
		totalBars = 1
	}
	totalTicks := int64(totalBars) * barTicks

	// Ensure step at tick 0 reflects header tempo if no @1.1.1 step was written.
	effectiveBaseMilli := defaultMilli
	if len(steps) == 0 || steps[0].Tick > 0 {
		steps = append([]CicadaTempoStep{{
			Bar: 1, Beat: 1, Step: 1, Tick: 0,
			BPM: score.TempoBPM, BPMMilli: defaultMilli, Seconds: 0, Line: 1,
		}}, steps...)
	} else {
		effectiveBaseMilli = steps[0].BPMMilli
		score.TempoBPM = steps[0].BPM
	}
	for i := range steps {
		steps[i].Seconds = roundCicadaSec(ticksToSeconds(effectiveBaseMilli, steps, steps[i].Tick))
	}
	score.TempoChanges = steps

	sort.SliceStable(markers, func(i, j int) bool { return markers[i].Tick < markers[j].Tick })
	sort.SliceStable(places, func(i, j int) bool { return places[i].StartTick < places[j].StartTick })

	// Partition [0, totalTicks] into clean, non-overlapping sections.
	boundarySet := map[int64]bool{0: true, totalTicks: true}
	markerAt := map[int64]string{}
	for _, m := range markers {
		if m.Tick >= 0 && m.Tick < totalTicks {
			boundarySet[m.Tick] = true
			if markerAt[m.Tick] == "" {
				markerAt[m.Tick] = m.Name
			}
		}
	}
	if len(markers) == 0 {
		for _, st := range steps {
			if st.Tick > 0 && st.Tick < totalTicks {
				boundarySet[st.Tick] = true
			}
		}
		for _, pl := range places {
			barAlignedStart := (pl.StartTick / barTicks) * barTicks
			if barAlignedStart >= 0 && barAlignedStart < totalTicks {
				boundarySet[barAlignedStart] = true
			}
			barAlignedEnd := ((pl.EndTick + barTicks - 1) / barTicks) * barTicks
			if barAlignedEnd > 0 && barAlignedEnd <= totalTicks {
				boundarySet[barAlignedEnd] = true
			}
		}
	}

	boundaries := make([]int64, 0, len(boundarySet))
	for b := range boundarySet {
		boundaries = append(boundaries, b)
	}
	sort.Slice(boundaries, func(i, j int) bool { return boundaries[i] < boundaries[j] })

	totalDeclared := max(1, len(score.Tracks))
	type rawSpan struct {
		startTick int64
		endTick   int64
		rawName   string
	}
	var spans []rawSpan
	for i := 0; i+1 < len(boundaries); i++ {
		sTick, eTick := boundaries[i], boundaries[i+1]
		if eTick <= sTick {
			continue
		}
		name := markerAt[sTick]
		if name == "" {
			name = inferPlacementGroupName(places, sTick, eTick)
		}
		if name == "" {
			barNum := int(sTick/barTicks) + 1
			name = fmt.Sprintf("bar_%d", barNum)
		}
		spans = append(spans, rawSpan{startTick: sTick, endTick: eTick, rawName: name})
	}

	baseCounts := map[string]int{}
	for _, sp := range spans {
		baseCounts[humanizeCicadaName(sp.rawName)]++
	}
	baseSeen := map[string]int{}
	usedLabels := map[string]bool{}

	for idx, sp := range spans {
		activeTracks := map[string]bool{}
		hasDrums := false
		for _, pl := range places {
			if max(sp.startTick, pl.StartTick) < min(sp.endTick, pl.EndTick) {
				activeTracks[pl.Track] = true
				if isDrumTrack(trackSet[pl.Track], score.Patterns[pl.Content]) {
					hasDrums = true
				}
			}
		}
		activeCount := len(activeTracks)
		intensity := clampCicadaIntensity(activeCount, totalDeclared)
		if activeCount == 0 {
			intensity = 0.15
		}

		startSec := ticksToSeconds(effectiveBaseMilli, steps, sp.startTick)
		endSec := ticksToSeconds(effectiveBaseMilli, steps, sp.endTick)
		startBPM := tempoAtTick(score.TempoBPM, steps, sp.startTick)
		endBPM := tempoAtTick(score.TempoBPM, steps, max(sp.startTick, sp.endTick-1))
		barStart := int(sp.startTick/barTicks) + 1
		barCount := max(1, int((sp.endTick-sp.startTick+barTicks-1)/barTicks))

		base := humanizeCicadaName(sp.rawName)
		baseSeen[base]++
		label := base
		if baseCounts[base] > 1 && !endsWithDigits(base) {
			label = fmt.Sprintf("%s %d", base, baseSeen[base])
		}
		label = uniqueSectionLabel(label, usedLabels)

		tempoDesc := fmt.Sprintf("%.3g BPM", startBPM)
		if math.Abs(endBPM-startBPM) >= 0.001 {
			tempoDesc = fmt.Sprintf("%.3g→%.3g BPM", startBPM, endBPM)
		}
		sec := CicadaSection{
			Index:        idx + 1,
			Scene:        sp.rawName,
			Label:        label,
			Kind:         inferCicadaSectionKind(sp.rawName),
			BarStart:     barStart,
			BarCount:     barCount,
			StartTick:    sp.startTick,
			EndTick:      sp.endTick,
			StartSeconds: roundCicadaSec(startSec),
			EndSeconds:   roundCicadaSec(endSec),
			Duration:     roundCicadaSec(endSec - startSec),
			BPM:          startBPM,
			EndBPM:       endBPM,
			ActiveTracks: activeCount,
			Intensity:    intensity,
			HasDrums:     hasDrums,
			Note:         fmt.Sprintf("Cicada arrange %q · bars %d–%d (%d bars) · %s · %d active tracks.", sp.rawName, barStart, barStart+barCount-1, barCount, tempoDesc, activeCount),
		}
		score.Sections = append(score.Sections, sec)

		endCopy := sec.EndSeconds
		score.Cues = append(score.Cues, CicadaCue{
			Label:        fmt.Sprintf("%s (Bar %d · %s)", sec.Label, barStart, tempoDesc),
			StartSeconds: sec.StartSeconds,
			EndSeconds:   &endCopy,
			Bar:          barStart,
			Beat:         1,
			Kind:         "section",
		})
	}

	// Add explicit tempo-change cues when a tempo step occurs inside a section or after bar 1.
	cueAtTick := map[int64]bool{}
	for _, sec := range score.Sections {
		cueAtTick[sec.StartTick] = true
	}
	for _, st := range steps {
		if st.Tick > 0 && !cueAtTick[st.Tick] && st.Tick < totalTicks {
			score.Cues = append(score.Cues, CicadaCue{
				Label:        fmt.Sprintf("Tempo %.3g BPM (@%d.%d.%d)", st.BPM, st.Bar, st.Beat, st.Step),
				StartSeconds: st.Seconds,
				Bar:          st.Bar,
				Beat:         st.Beat,
				Kind:         "tempo",
			})
		}
	}
	sort.SliceStable(score.Cues, func(i, j int) bool {
		return score.Cues[i].StartSeconds < score.Cues[j].StartSeconds
	})

	score.TotalBars = totalBars
	score.TotalTicks = totalTicks
	score.DurationSeconds = roundCicadaSec(ticksToSeconds(effectiveBaseMilli, steps, totalTicks))
}

func inferPlacementGroupName(places []resolvedPlacement, startTick, endTick int64) string {
	var starting []string
	var active []string
	for _, pl := range places {
		if pl.StartTick >= startTick && pl.StartTick < endTick {
			starting = append(starting, pl.Name)
		} else if max(startTick, pl.StartTick) < min(endTick, pl.EndTick) {
			active = append(active, pl.Name)
		}
	}
	candidates := starting
	if len(candidates) == 0 {
		candidates = active
	}
	if len(candidates) == 0 {
		return ""
	}
	if len(candidates) == 1 {
		return candidates[0]
	}
	firstPrefix := splitCicadaWords(candidates[0])[0]
	allShare := firstPrefix != ""
	for _, c := range candidates[1:] {
		words := splitCicadaWords(c)
		if len(words) == 0 || !strings.EqualFold(words[0], firstPrefix) {
			allShare = false
			break
		}
	}
	if allShare {
		return firstPrefix
	}
	return candidates[0]
}

func splitCicadaWords(name string) []string {
	return strings.FieldsFunc(strings.TrimSpace(name), func(r rune) bool {
		return r == '_' || r == '-' || r == '.' || unicode.IsSpace(r)
	})
}

func humanizeCicadaName(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "pre-chorus" || lower == "pre_chorus" || lower == "prechorus" {
		return "Pre-Chorus"
	}
	words := splitCicadaWords(name)
	if len(words) == 0 {
		return "Section"
	}
	for i, w := range words {
		runes := []rune(w)
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
			for j := 1; j < len(runes); j++ {
				runes[j] = unicode.ToLower(runes[j])
			}
			words[i] = string(runes)
		}
	}
	return strings.Join(words, " ")
}

func endsWithDigits(s string) bool {
	s = strings.TrimSpace(s)
	return len(s) > 0 && isASCIIDigit(s[len(s)-1])
}

func uniqueSectionLabel(base string, used map[string]bool) string {
	candidate := base
	for n := 2; used[strings.ToLower(candidate)]; n++ {
		candidate = fmt.Sprintf("%s (%d)", base, n)
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

func inferCicadaSectionKind(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "pre-chorus"), strings.Contains(lower, "pre_chorus"), strings.Contains(lower, "prechorus"), strings.Contains(lower, "build"), strings.Contains(lower, "lift"):
		return "pre-chorus"
	case strings.Contains(lower, "chorus"), strings.Contains(lower, "hook"), strings.Contains(lower, "drop"), strings.Contains(lower, "refrain"), strings.Contains(lower, "climax"), strings.Contains(lower, "finale"):
		return "chorus"
	case strings.Contains(lower, "verse"), strings.Contains(lower, "stanza"), strings.Contains(lower, "rising"):
		return "verse"
	case strings.Contains(lower, "bridge"), strings.Contains(lower, "turn"):
		return "bridge"
	case strings.Contains(lower, "intro"), strings.Contains(lower, "open"), strings.Contains(lower, "prelude"):
		return "intro"
	case strings.Contains(lower, "outro"), strings.Contains(lower, "coda"), strings.Contains(lower, "ending"), strings.Contains(lower, "tail"):
		return "outro"
	case strings.Contains(lower, "inst"), strings.Contains(lower, "solo"), strings.Contains(lower, "break"), strings.Contains(lower, "interlude"), strings.Contains(lower, "breathing"):
		return "instrumental"
	default:
		return "other"
	}
}

func clampCicadaIntensity(activeTracks, totalTracks int) float64 {
	if activeTracks <= 0 {
		return 0.2
	}
	if totalTracks <= 0 {
		totalTracks = 1
	}
	ratio := float64(activeTracks) / float64(totalTracks)
	if ratio < 0.25 {
		return 0.25
	}
	if ratio > 1.0 {
		return 1.0
	}
	return math.Round(ratio*1000) / 1000
}

func roundCicadaSec(v float64) float64 {
	return math.Round(v*1e6) / 1e6
}

var cicadaScaleIntervals = map[string][]int{
	"minor":    {0, 2, 3, 5, 7, 8, 10},
	"major":    {0, 2, 4, 5, 7, 9, 11},
	"dorian":   {0, 2, 3, 5, 7, 9, 10},
	"phrygian": {0, 1, 3, 5, 7, 8, 10},
	"harmonic": {0, 2, 3, 5, 7, 8, 11},
	"pent":     {0, 3, 5, 7, 10},
	"mixo":     {0, 2, 4, 5, 7, 9, 10},
	"blues":    {0, 3, 5, 6, 7, 10},
}

func midiToHz(note float64) float64 {
	return 440.0 * math.Pow(2.0, (note-69.0)/12.0)
}

func scaleDegreeSemitones(mode string, degreeIndex int) int {
	scale, ok := cicadaScaleIntervals[mode]
	if !ok || len(scale) == 0 {
		scale = cicadaScaleIntervals["minor"]
	}
	octaves := degreeIndex / len(scale)
	idx := degreeIndex % len(scale)
	if idx < 0 {
		idx += len(scale)
		octaves--
	}
	return octaves*12 + scale[idx]
}

// LookupCicadaBinary resolves STORYBOARD_CICADA_BIN or "cicada" in PATH.
// Setting STORYBOARD_CICADA_BIN="none" forces the pure-Go synthesizer fallback.
func LookupCicadaBinary() (string, bool) {
	if env := strings.TrimSpace(os.Getenv("STORYBOARD_CICADA_BIN")); env != "" {
		if strings.EqualFold(env, "none") || strings.EqualFold(env, "off") || env == "0" {
			return "", false
		}
		if info, err := os.Stat(env); err == nil && !info.IsDir() {
			return env, true
		}
		if resolved, err := exec.LookPath(env); err == nil {
			return resolved, true
		}
		return "", false
	}
	resolved, err := exec.LookPath("cicada")
	if err != nil {
		return "", false
	}
	return resolved, true
}

// RenderCicadaWAV parses source, renders via the real cicada CLI when installed,
// and falls back to the deterministic pure-Go GoSX PCM16 synthesizer otherwise.
func RenderCicadaWAV(ctx context.Context, source string) ([]byte, *CicadaScore, string, error) {
	score, err := ParseCicadaScore(source)
	if err != nil {
		return nil, nil, "", err
	}
	if bin, ok := LookupCicadaBinary(); ok {
		if data, cliErr := renderCicadaViaCLI(ctx, bin, source); cliErr == nil && len(data) > 44 {
			return data, score, "cicada-cli", nil
		}
	}
	data, err := SynthesizeCicadaWAV(score)
	if err != nil {
		return nil, nil, "", err
	}
	return data, score, "gosx-synth", nil
}

func renderCicadaViaCLI(ctx context.Context, bin, source string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	tmpDir, err := os.MkdirTemp("", "sbd-cicada-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	scorePath := filepath.Join(tmpDir, "score.cicada")
	wavPath := filepath.Join(tmpDir, "mix.wav")
	if err := os.WriteFile(scorePath, []byte(source), 0600); err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(runCtx, bin, "render", scorePath, "-o", wavPath, "--rate", "44100", "--bits", "16", "--tail", "0s")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// Retry minimal flags for older CLI builds.
		cmd2 := exec.CommandContext(runCtx, bin, "render", scorePath, "-o", wavPath)
		if err2 := cmd2.Run(); err2 != nil {
			return nil, fmt.Errorf("cicada render failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
		}
	}
	return os.ReadFile(wavPath)
}

type synthBarSpec struct {
	startFrame int
	endFrame   int
	beatFrames []int
	intensity  float64
	hasDrums   bool
	bassHz     float64
	fifthHz    float64
	chordHz    [3]float64
	arpHz      [4]float64
}

// SynthesizeCicadaWAV renders a clean, deterministic 44.1 kHz 16-bit stereo PCM WAV
// guide track matching the score's key, mode, meter, piecewise tempo map, and scene intensity.
func SynthesizeCicadaWAV(score *CicadaScore) ([]byte, error) {
	if score == nil {
		return nil, fmt.Errorf("parsed Cicada score is required")
	}
	if score.DurationSeconds <= 0 || score.DurationSeconds > cicadaMaxSynthSecond {
		return nil, fmt.Errorf("score duration %.2fs is outside synthesizable range (0–600s)", score.DurationSeconds)
	}

	rate := cicadaSynthRate
	totalFrames := max(rate/4, int(math.Ceil(score.DurationSeconds*float64(rate))))
	left := make([]float64, totalFrames)
	right := make([]float64, totalFrames)

	beatTicks := cicadaTicksPerWhole / int64(score.MeterUnit)
	barTicks := int64(score.MeterBeats) * beatTicks
	baseMilli := int64(math.Round(score.TempoBPM * 1000))
	if len(score.TempoChanges) > 0 && score.TempoChanges[0].Tick == 0 {
		baseMilli = score.TempoChanges[0].BPMMilli
	}

	rootSemi := validCicadaRoots[score.KeyRoot]
	progression := [4]int{0, 5, 2, 6} // i - VI - III - VII in minor/dorian, I - vi - iii - vii in major
	if score.KeyMode == "major" || score.KeyMode == "mixo" {
		progression = [4]int{0, 4, 5, 3} // I - V - vi - IV
	} else if score.KeyMode == "pent" || score.KeyMode == "blues" {
		progression = [4]int{0, 3, 4, 2}
	}

	sectionAtTick := func(tick int64) CicadaSection {
		for _, sec := range score.Sections {
			if tick >= sec.StartTick && tick < sec.EndTick {
				return sec
			}
		}
		if len(score.Sections) > 0 {
			return score.Sections[len(score.Sections)-1]
		}
		return CicadaSection{Intensity: 0.7, HasDrums: true}
	}

	bars := make([]synthBarSpec, 0, score.TotalBars)
	for b := 0; b < score.TotalBars; b++ {
		bStartTick := int64(b) * barTicks
		bEndTick := bStartTick + barTicks
		sFrame := min(totalFrames, int(math.Round(ticksToSeconds(baseMilli, score.TempoChanges, bStartTick)*float64(rate))))
		eFrame := min(totalFrames, int(math.Round(ticksToSeconds(baseMilli, score.TempoChanges, bEndTick)*float64(rate))))
		if eFrame <= sFrame {
			continue
		}
		sec := sectionAtTick(bStartTick)
		deg := progression[b%len(progression)]
		bassMidi := float64(36 + rootSemi + scaleDegreeSemitones(score.KeyMode, deg))
		if bassMidi > 47 {
			bassMidi -= 12
		}
		fifthMidi := bassMidi + 7
		padBase := bassMidi + 24
		c0 := midiToHz(padBase)
		c1 := midiToHz(float64(60 + rootSemi + scaleDegreeSemitones(score.KeyMode, deg+2)))
		c2 := midiToHz(float64(60 + rootSemi + scaleDegreeSemitones(score.KeyMode, deg+4)))
		a3 := midiToHz(float64(72 + rootSemi + scaleDegreeSemitones(score.KeyMode, deg)))

		bFrames := make([]int, score.MeterBeats)
		for k := 0; k < score.MeterBeats; k++ {
			btTick := bStartTick + int64(k)*beatTicks
			bFrames[k] = min(totalFrames-1, int(math.Round(ticksToSeconds(baseMilli, score.TempoChanges, btTick)*float64(rate))))
		}
		bars = append(bars, synthBarSpec{
			startFrame: sFrame,
			endFrame:   eFrame,
			beatFrames: bFrames,
			intensity:  max(0.25, sec.Intensity),
			hasDrums:   sec.HasDrums || sec.Intensity >= 0.65,
			bassHz:     midiToHz(bassMidi),
			fifthHz:    midiToHz(fifthMidi),
			chordHz:    [3]float64{c0, c1, c2},
			arpHz:      [4]float64{c0 * 2, c1 * 2, c2 * 2, a3},
		})
	}

	// Deterministic PRNG seeded by score.Seed for crisp hi-hat / snare noise transients.
	rng := uint64(score.Seed)*0x9e3779b97f4a7c15 + 0xbf58476d1ce4e5b9
	nextNoise := func() float64 {
		rng ^= rng >> 12
		rng ^= rng << 25
		rng ^= rng >> 27
		v := rng * 0x2545f4914f6cdd1d
		return float64(int64(v>>32)-0x80000000) / float64(0x80000000)
	}

	invRate := 1.0 / float64(rate)
	var bassPhase, padPhase0, padPhase1, padPhase2, arpPhase float64

	for _, bar := range bars {
		barLen := bar.endFrame - bar.startFrame
		if barLen <= 0 {
			continue
		}
		padAmp := 0.10 + 0.14*bar.intensity
		bassAmp := 0.16 + 0.20*bar.intensity
		arpAmp := 0.0
		if bar.intensity >= 0.6 {
			arpAmp = 0.07 * bar.intensity
		}

		// Render continuous stereo chord pad, bass pulse, and optional arpeggio across the bar.
		subBeats := max(1, len(bar.beatFrames)*2)
		for f := bar.startFrame; f < bar.endFrame; f++ {
			relBar := float64(f-bar.startFrame) / float64(barLen)
			barEnv := 1.0
			if f-bar.startFrame < 180 {
				barEnv = float64(f-bar.startFrame) / 180.0
			} else if bar.endFrame-f < 220 {
				barEnv = float64(bar.endFrame-f) / 220.0
			}

			// Bass eighth-note pulse alternating root and fifth on off-eighths.
			subPos := relBar * float64(subBeats)
			subIdx := int(subPos)
			subFrac := subPos - float64(subIdx)
			bFreq := bar.bassHz
			if subIdx%2 == 1 {
				bFreq = bar.fifthHz
			}
			bassEnv := math.Exp(-3.4 * subFrac)
			if subFrac < 0.015 {
				bassEnv *= subFrac / 0.015
			}
			bassPhase += 2 * math.Pi * bFreq * invRate
			if bassPhase > 2*math.Pi {
				bassPhase -= 2 * math.Pi
			}
			bassSig := (0.78*math.Sin(bassPhase) + 0.22*math.Sin(2*bassPhase)) * bassAmp * bassEnv * barEnv

			// Stereo detuned warm triad pad.
			padPhase0 += 2 * math.Pi * bar.chordHz[0] * invRate
			padPhase1 += 2 * math.Pi * (bar.chordHz[1] * 1.002) * invRate
			padPhase2 += 2 * math.Pi * (bar.chordHz[2] * 0.998) * invRate
			p0 := math.Sin(padPhase0) + 0.25*math.Sin(2*padPhase0)
			p1 := math.Sin(padPhase1)
			p2 := math.Sin(padPhase2)
			padL := (0.45*p0 + 0.38*p1 + 0.24*p2) * padAmp * barEnv
			padR := (0.45*p0 + 0.24*p1 + 0.38*p2) * padAmp * barEnv

			// Shimmering 16th-note arpeggio on high-intensity sections (Chorus / Finale).
			var arpL, arpR float64
			if arpAmp > 0 {
				arpSteps := max(4, len(bar.beatFrames)*4)
				arpPos := relBar * float64(arpSteps)
				arpIdx := int(arpPos)
				arpFrac := arpPos - float64(arpIdx)
				aFreq := bar.arpHz[arpIdx%4]
				arpEnv := math.Exp(-5.5 * arpFrac)
				arpPhase += 2 * math.Pi * aFreq * invRate
				aSig := math.Sin(arpPhase) * arpAmp * arpEnv * barEnv
				if arpIdx%2 == 0 {
					arpL, arpR = aSig*0.85, aSig*0.45
				} else {
					arpL, arpR = aSig*0.45, aSig*0.85
				}
			}

			left[f] += bassSig + padL + arpL
			right[f] += bassSig + padR + arpR
		}

		// Overlay crisp beat transients, pitched kick, snare backbeat, and hi-hat shimmer.
		for beatIdx, bStart := range bar.beatFrames {
			isDownbeat := beatIdx == 0
			isBackbeat := bar.hasDrums && len(bar.beatFrames) >= 2 && beatIdx%2 == 1
			playKick := isDownbeat || (bar.hasDrums && beatIdx%2 == 0)

			// Kick + bar accent transient.
			if playKick {
				kickLen := min(int(0.18*float64(rate)), totalFrames-bStart)
				amp := 0.44 + 0.18*bar.intensity
				if !isDownbeat {
					amp *= 0.82
				}
				var kPhase float64
				for k := 0; k < kickLen; k++ {
					t := float64(k) * invRate
					freq := 48.0 + 112.0*math.Exp(-t*48.0)
					kPhase += 2 * math.Pi * freq * invRate
					env := math.Exp(-t * 15.0)
					click := 0.0
					if isDownbeat && t < 0.012 {
						click = 0.24 * math.Sin(2*math.Pi*1950.0*t) * math.Exp(-t*260.0)
					}
					v := amp*math.Sin(kPhase)*env + click
					left[bStart+k] += v
					right[bStart+k] += v
				}
			} else if !isBackbeat {
				// Gentle rhythmic metronome pulse in sparse/drumless bars so beat grid stays audible.
				pulseLen := min(int(0.045*float64(rate)), totalFrames-bStart)
				for k := 0; k < pulseLen; k++ {
					t := float64(k) * invRate
					v := 0.16 * math.Sin(2*math.Pi*880.0*t) * math.Exp(-t*95.0)
					left[bStart+k] += v * 0.9
					right[bStart+k] += v * 1.1
				}
			}

			// Snare / rimshot backbeat + high-frequency noise burst.
			if isBackbeat {
				snareLen := min(int(0.14*float64(rate)), totalFrames-bStart)
				amp := 0.30 + 0.14*bar.intensity
				for k := 0; k < snareLen; k++ {
					t := float64(k) * invRate
					body := math.Sin(2*math.Pi*195.0*t) * math.Exp(-t*28.0)
					snap := nextNoise() * math.Exp(-t*38.0)
					v := amp * (0.45*body + 0.55*snap)
					left[bStart+k] += v * 0.96
					right[bStart+k] += v * 1.04
				}
			}

			// Crisp high-frequency hi-hat tick on beats and off-beats when drums are active.
			if bar.hasDrums {
				hatLen := min(int(0.035*float64(rate)), totalFrames-bStart)
				var prev float64
				for k := 0; k < hatLen; k++ {
					t := float64(k) * invRate
					n := nextNoise()
					hp := n - prev // simple 1st-order highpass for >3 kHz shimmer
					prev = n
					v := 0.12 * bar.intensity * hp * math.Exp(-t*110.0)
					left[bStart+k] += v * 1.08
					right[bStart+k] += v * 0.92
				}
			}
		}
	}

	// Soft-clip master bus and apply GoSX click-free tail fade.
	for i := 0; i < totalFrames; i++ {
		left[i] = 0.88 * math.Tanh(left[i]*1.15)
		right[i] = 0.88 * math.Tanh(right[i]*1.15)
	}
	wav.FadeTail(min(640, totalFrames/8), left, right)

	pcm := wav.PCM16(2, rate, totalFrames, func(f, c int) int16 {
		s := left[f]
		if c == 1 {
			s = right[f]
		}
		if s > 1 {
			s = 1
		} else if s < -1 {
			s = -1
		}
		return int16(math.Round(s * 32767.0))
	})
	return pcm, nil
}
