package audition

import (
	"bytes"
	"io"
	"strconv"

	"github.com/go-json-experiment/json/jsontext"
)

// Use the token codec already in the editor. A reflective JSON decoder
// would add over a megabyte to the shared WebAssembly download.
func (f sessionFile) encode() ([]byte, error) {
	var out bytes.Buffer
	e := jsontext.NewEncoder(&out, jsontext.WithIndent("  "))
	var err error
	put := func(tokens ...jsontext.Token) {
		for _, t := range tokens {
			if err == nil {
				err = e.WriteToken(t)
			}
		}
	}
	str := jsontext.String
	write := func(name string, t TakeState) {
		put(str(name), jsontext.BeginObject,
			str("name"), str(t.Name), str("sha256"), str(t.SHA256),
			str("duration_ms"), jsontext.Int(t.Duration), str("picture_start_ms"), jsontext.Int(t.Start),
			str("timings"), str(t.Timings), jsontext.EndObject)
	}
	put(jsontext.BeginObject, str("kind"), str(f.Kind))
	write("take_a", f.A)
	write("take_b", f.B)
	put(str("manual_pairs_ms"), jsontext.BeginArray)
	for _, p := range f.Pairs {
		put(jsontext.BeginArray, jsontext.Int(p[0]), jsontext.Int(p[1]), jsontext.EndArray)
	}
	put(jsontext.EndArray, jsontext.EndObject)
	return out.Bytes(), err
}

// Require every field exactly once. In particular an absent picture start
// cannot silently become zero, and an absent cue list cannot clear a take.
func readSession(raw []byte) (sessionFile, bool) {
	var f sessionFile
	d := jsontext.NewDecoder(bytes.NewReader(raw))
	accept := func(want jsontext.Kind) bool { t, e := d.ReadToken(); return e == nil && t.Kind() == want }
	text := func(v *string) bool {
		t, e := d.ReadToken()
		if e != nil || t.Kind() != '"' {
			return false
		}
		*v = t.String()
		return true
	}
	number := func(v *int64) bool {
		t, e := d.ReadToken()
		if e != nil || t.Kind() != '0' {
			return false
		}
		*v, e = strconv.ParseInt(t.String(), 10, 64)
		return e == nil
	}
	object := func(fields int, read func(string) bool) bool {
		if !accept('{') {
			return false
		}
		for range fields {
			var key string
			if !text(&key) || !read(key) {
				return false
			}
		}
		return accept('}')
	}
	take := func(t *TakeState) bool {
		return object(5, func(key string) bool {
			switch key {
			case "name":
				return text(&t.Name)
			case "sha256":
				return text(&t.SHA256)
			case "timings":
				return text(&t.Timings)
			case "duration_ms":
				return number(&t.Duration)
			case "picture_start_ms":
				return number(&t.Start)
			}
			return false
		})
	}
	ok := object(4, func(key string) bool {
		switch key {
		case "kind":
			return text(&f.Kind)
		case "take_a":
			return take(&f.A)
		case "take_b":
			return take(&f.B)
		case "manual_pairs_ms":
			if !accept('[') {
				return false
			}
			for d.PeekKind() == '[' {
				var p [2]int64
				if len(f.Pairs) >= 500 || !accept('[') || !number(&p[0]) || !number(&p[1]) || !accept(']') {
					return false
				}
				f.Pairs = append(f.Pairs, p)
			}
			return accept(']')
		}
		return false
	})
	_, err := d.ReadToken()
	return f, ok && err == io.EOF
}
