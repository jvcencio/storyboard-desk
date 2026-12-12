package main

import (
	"strings"

	"m31labs.dev/gosx"
)

// Only the generated example gets these entry points. A trial or a user
// project with the same title has no sample identity.
func (w workspacePage) sampleBoard() bool {
	return w.labMode() && !w.shared && w.store.labSample != "" && w.store.labSample == shotText(w.project, "id")
}

func (w workspacePage) sampleShortcuts() gosx.Node {
	id := shotText(w.project, "id")
	items := []any{attrs("aria-label", "Sample shortcuts"), el("strong", txt("Try the sample"))}
	shortcut := func(title, href string) { items = append(items, link(title, href, "ready-link")) }
	if object(w.project, "soundtrack") == nil {
		shortcut("Compare two songs", pageURL(id, "audition", "", "")+"&example=songs#cue-comparison")
	}
	shortcut("Draft a Suno brief", pageURL(id, "audition", "", "")+"&example=tempo#song-tempo")
	for _, shot := range w.shots {
		var stills []string
		for _, a := range list(shot, "assets") {
			if shotText(a, "kind") == "keyframe" && shotText(a, "binned_at") == "" {
				stills = append(stills, (libraryTake{shot, a}).key())
			}
			if len(stills) == 2 {
				break
			}
		}
		if len(stills) == 2 {
			f := readLibraryQuery(nil)
			f.kind, f.pin, f.pair = "keyframe", stills[0], stills[1]
			u := f.href(id, shotText(shot, "id"), "", w.promptProvider)
			shortcut("Compare two stills", strings.TrimSuffix(u, "#takes")+"#compare-takes")
			break
		}
	}
	shortcut("Find missing clips", pageURL(id, "readiness", "", "")+"&show=missing#readiness")
	return cls("nav", "sample-shortcuts", items...)
}
