package main

import (
	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
	"math"
	"math/rand"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestCutAdjustment(t *testing.T) {
	s := testStore(t)
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	p, e := s.MusicCue(id, documentRevision(p), "New cue", 4.25, nil, "", false)
	if e != nil {
		t.Fatal(e)
	}
	p, e = s.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	original := list(p, "shots")
	sid := shotText(original[0], "id")
	h := &workspaceHandler{store: s, csrf: "test"}
	base := pageURL(id, "cut", sid, "Ridge")
	rev := strconv.Itoa(documentRevision(p))
	path := base + "&revision=" + rev + "&at=4.250"
	before := storeHashes(t, s.path)
	labPage(t, h, path, 404)
	if response := workspacePost(h, "/adjust-cut", url.Values{"project": {id}, "shot": {sid}, "revision": {rev}, "csrf": {"test"}}); response.Code != 404 {
		t.Fatal(response.Code)
	}
	s.lab = true
	page := labPage(t, h, path, 200)
	if form := labPage(t, h, base, 200); !strings.Contains(form, "Preview at cue") || !strings.Contains(form, "New cue") || strings.Contains(form, "Over the ridge") {
		t.Fatal("expected only the current song's markers")
	}
	for _, need := range []string{"First light", "At the crossing", "Apply cut", "Total unchanged", "3.125 → 4.250", "scene filter", "First refrain · 020 At the crossing → 010 First light"} {
		if !strings.Contains(page, need) {
			t.Errorf("missing %q", need)
		}
	}
	getForm := func(body, action string) url.Values {
		t.Helper()
		forms := renderedInputs(t, body, action)
		if len(forms) != 1 {
			t.Fatalf("%s: %d forms", action, len(forms))
		}
		vals := url.Values{}
		for k, v := range forms[0] {
			vals.Set(k, v)
		}
		return vals
	}
	for _, bad := range []string{"0", "3.125", "8.001", "9", "1.1111", "-Inf", "NaN", "abc"} {
		if strings.Contains(labPage(t, h, base+"&revision="+rev+"&at="+bad, 200), "Apply cut") {
			t.Fatal("accepted", bad)
		}
	}
	if strings.Contains(labPage(t, h, base+"&revision=0&at=4", 200), "Apply cut") {
		t.Fatal("offered stale preview")
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("preview changed project")
	}
	form := getForm(page, "/adjust-cut")
	expected := form.Get("boundary")
	form.Set("boundary", "mismatched")
	if r := workspacePost(h, "/adjust-cut", form); r.Code != 409 {
		t.Fatal("bad boundary", r.Code)
	}
	form.Set("boundary", expected)
	if r := workspacePost(h, "/adjust-cut", form); r.Code != 303 || !strings.Contains(r.Header().Get("Location"), "scene=Ridge") {
		t.Fatal(r.Code, r.Header().Get("Location"))
	}
	saved, e := s.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	shots := list(saved, "shots")
	if number(shots[0], "duration") != 4.25 || number(shots[1], "duration") != 4.75 || !reflect.DeepEqual(shots[2], original[2]) || !reflect.DeepEqual(saved["music_cues"], p["music_cues"]) || !reflect.DeepEqual(saved["music_sections"], p["music_sections"]) {
		t.Fatal("changed extra fields or timing")
	}
	undo := getForm(labPage(t, h, base, 200), "/undo-cut")
	if r := workspacePost(h, "/adjust-cut", form); r.Code != 409 || !strings.Contains(r.Body.String(), "No timing changed") {
		t.Fatal("stale preview", r.Code)
	}
	if r := workspacePost(h, "/undo-cut", undo); r.Code != 303 {
		t.Fatal("undo", r.Code)
	}
	if r := workspacePost(h, "/undo-cut", undo); r.Code != 409 {
		t.Fatal("stale undo", r.Code)
	}
	got, e := s.Load(id)
	if e != nil || !reflect.DeepEqual(p["shots"], got["shots"]) || documentRevision(got) != documentRevision(p)+2 {
		t.Fatal("undo failed", e)
	}
	if strings.Contains(labPage(t, h, base, 200), "Undo cut") {
		t.Fatal("stale undo action")
	}
}

func TestCutLimits(t *testing.T) {
	random := rand.New(rand.NewSource(97))
	for i := 0; i < 5000; i++ {
		start := float64(random.Intn(300000000)) / 100000
		a := 1 + float64(random.Intn(5900000))/100000
		b := 1 + float64(random.Intn(5900000))/100000
		pair := cutPair{start: start, at: start + a, end: start + a + b, left: ProjectDocument{"duration": rawValue(a)}, right: ProjectDocument{"duration": rawValue(b)}}
		low, high := pair.limits()
		for _, at := range []int64{low - 1, low, high, high + 1, (low + high) / 2} {
			e := pair.adjust(at)
			valid := at >= low && at <= high && at != audition.Millis(pair.at)
			if valid != (e == nil) {
				t.Fatal(pair.start, a, b, low, high, at, e)
			}
			if !valid {
				continue
			}
			first, second := number(pair.left, "duration"), number(pair.right, "duration")
			if math.Abs(first+second-(a+b)) > 1e-9 || audition.Millis(start+first) != at || first < 1 || first > 60 || second < 1 || second > 60 {
				t.Fatal("boundary shifted", a, b, at, first, second)
			}
		}
	}
}
