package main

import (
	"encoding/json"
	"fmt"

	"m31labs.dev/gosx"
)

type onboardingBeat struct {
	Title    string
	Duration float64
}

type onboardingStarter struct {
	ID           string
	Title        string
	Subtitle     string
	Badges       []string
	Description  string
	ButtonLabel  string
	Beats        []onboardingBeat
	TemplateJSON string
}

func mustMarshalStarterTemplate(doc map[string]any) string {
	b, err := json.Marshal(doc)
	if err != nil {
		panic("onboarding starter template marshal failed: " + err.Error())
	}
	return string(b)
}

var studioOnboardingStarters = []onboardingStarter{
	{
		ID:          "western-vignette",
		Title:       "Western Vignette Demo",
		Subtitle:    "3 shots · 16:9",
		Badges:      []string{"3 shots", "16:9", "3D · Sketch · Review"},
		Description: "The classic 3-shot cowboy porch observation story — ready to block in 3D, sketch on the 2D pad, or play back in Review immediately.",
		ButtonLabel: "Launch Western Vignette Demo",
		Beats: []onboardingBeat{
			{Title: "Time to spare", Duration: 5},
			{Title: "A small gesture", Duration: 5},
			{Title: "Let it drift", Duration: 5},
		},
		TemplateJSON: mustMarshalStarterTemplate(map[string]any{
			"template_kind": "storyboard-project-v1",
			"title":         "A quiet break",
			"brief":         "Cowboy smoking a cigarette, just hanging out. A quiet 15-second observation in three shots. Ready to block in 3D, sketch, or review immediately.",
			"aspect":        "16:9",
			"music_video":   false,
			"look":          "Candid Western photography. An adult cowboy in a faded blue work shirt, brown felt hat, worn jeans and scuffed brown boots on a weathered timber ranch porch in soft late-afternoon side light, faded earth tones, restrained contrast and subtle grain.",
			"continuity":    "Same adult cowboy, blue shirt, brown hat, wooden chair and ranch porch throughout. Cigarette remains in his right hand. Match light direction, screen position, doorway and fence layout between shots.",
			"episode_notes": "Three-shot observational vignette. Open Shot 010 in 3D Blocking (Ranch Porch set preset) or Sketch Pad, then play the cut in Review.",
			"references":    []any{},
			"shots": []map[string]any{
				{
					"scene":        "01 · Ranch Porch",
					"story_status": "proposed",
					"title":        "Time to spare",
					"duration":     5,
					"purpose":      "Place the cowboy in an ordinary, quiet environment and establish his ease.",
					"composition":  "Wide environmental shot of one adult cowboy seated loosely in a weathered wooden chair on a modest ranch porch. Full body and boots visible, right elbow on the armrest, cigarette held low in his right hand. Cowboy occupies the right third; shaded doorway behind him and fence beyond.",
					"start_state":  "Cowboy seated relaxed in the porch chair, right hand resting low with cigarette.",
					"action":       "Over five seconds, the seated cowboy makes a small shift in the chair and rests his shoulders while a thin wisp of smoke drifts upward. Keep gestures small and unhurried.",
					"camera":       "Fixed eye-level wide shot. Hold the composition throughout.",
					"end_state":    "Settled posture in the chair, smoke drifting gently into late-afternoon air.",
					"sound":        "Soft wind, a faint wooden chair creak and distant birds. Quiet ambience.",
					"continuity":   "Establish the chair, doorway and fence positions. Right hand holds the cigarette.",
					"transition":   "Cut to a closer view of the same seated posture.",
				},
				{
					"scene":        "01 · Ranch Porch",
					"story_status": "proposed",
					"title":        "A small gesture",
					"duration":     5,
					"purpose":      "Let an everyday action carry the moment.",
					"composition":  "Medium three-quarter shot of the same adult cowboy seated in the same chair, framed from waist upward. Right hand holds the cigarette near chest level, ready to lift. Eyes look past camera; hat brim and shoulders clearly readable against the shaded doorway.",
					"start_state":  "Seated three-quarter view matching the wide shot's light and posture.",
					"action":       "The cowboy slowly lifts his right hand from chest level, brings the cigarette to his lips, pauses briefly, then lowers his hand toward the armrest. Head stays mostly still.",
					"camera":       "Fixed seated eye-level medium shot. Preserve screen direction from the wide shot.",
					"end_state":    "Right hand lowered near the armrest, ready for the exhale.",
					"sound":        "Continue the outdoor ambience with subtle clothing movement.",
					"continuity":   "Same face, hat, blue shirt, right hand and cigarette. Chair and lighting match Shot 010.",
					"transition":   "Cut after the hand lowers, leaving room for the exhale.",
				},
				{
					"scene":        "01 · Ranch Porch",
					"story_status": "proposed",
					"title":        "Let it drift",
					"duration":     5,
					"purpose":      "End on the feeling of having nowhere urgent to be.",
					"composition":  "Medium-wide shot of the same cowboy resting in his chair on the ranch porch. Right hand and cigarette lie low near the armrest. Head turned slightly toward open space beside him, with breathing room across the porch.",
					"start_state":  "Lowered right hand matching the end of Shot 020.",
					"action":       "The cowboy exhales a thin stream of smoke, lets his gaze drift farther off-screen, and settles into the chair while the smoke disperses naturally over five seconds.",
					"camera":       "Fixed eye-level medium-wide shot. Hold after the movement settles.",
					"end_state":    "Stillness on the porch as smoke clears.",
					"sound":        "Continuous wind and distant birds carrying the ending.",
					"continuity":   "Same clothing, face, chair, lighting and right-hand cigarette.",
					"transition":   "Hold on stillness for the final beat, then end the sequence.",
				},
			},
		}),
	},
	{
		ID:          "narrative-episode",
		Title:       "Narrative Episode Starter",
		Subtitle:    "3 shots · 16:9",
		Badges:      []string{"3 shots", "16:9", "Establish · Turn · Resolution"},
		Description: "Structured Establish / Turn / Resolution scaffold with camera, continuity, and start/end state prompts for narrative scenes.",
		ButtonLabel: "Start Narrative Episode",
		Beats: []onboardingBeat{
			{Title: "Establish the world", Duration: 5},
			{Title: "The turning point", Duration: 6},
			{Title: "Resolution & aftermath", Duration: 5},
		},
		TemplateJSON: mustMarshalStarterTemplate(map[string]any{
			"template_kind":         "storyboard-project-v1",
			"title":                 "Narrative Episode Starter",
			"brief":                 "A structured three-beat narrative scene following Establish, Turn, and Resolution. Replace the beats with your characters and setting to test one clear action per shot.",
			"aspect":                "16:9",
			"music_video":           false,
			"look":                  "Grounded cinematic framing with motivated natural key light, readable silhouettes, and restrained color palette. Attach visual references to lock wardrobe and environment.",
			"continuity":            "Preserve screen direction, eyeline geometry, and recurring props across Establish, Turn, and Resolution.",
			"episode_notes":         "Episode > scenes > shots. Establish location and stakes in Shot 010, introduce the shift in Shot 020, and hold on the emotional outcome in Shot 030.",
			"runtime_limit_seconds": 180,
			"references":            []any{},
			"shots": []map[string]any{
				{
					"scene":        "01 · Establish",
					"story_status": "proposed",
					"title":        "Establish the world",
					"duration":     5,
					"purpose":      "Orient the viewer in time, place, and the protagonist's starting intention.",
					"composition":  "Wide establishing composition placing the lead clearly within the environment with key foreground and background landmarks visible.",
					"start_state":  "Calm baseline before the inciting interruption.",
					"action":       "One readable everyday action that reveals what the character wants before anything changes.",
					"camera":       "Static wide frame or slow deliberate push-in.",
					"end_state":    "Character pauses as an off-screen cue draws attention.",
					"sound":        "Room tone and grounded environmental detail.",
					"continuity":   "Lock key light side, wardrobe silhouette, and screen-left/right layout.",
					"transition":   "Cut on the character's head turn.",
				},
				{
					"scene":        "02 · Turn",
					"story_status": "proposed",
					"title":        "The turning point",
					"duration":     6,
					"purpose":      "Deliver the shift or decision that changes the direction of the scene.",
					"composition":  "Closer medium framing isolating the character's reaction and the object or person driving the turn.",
					"start_state":  "Continues cleanly from the eyeline established at the end of Shot 010.",
					"action":       "Character registers the new information, hesitates for a beat, and commits to a physical response.",
					"camera":       "Eye-level medium shot with subtle forward tension.",
					"end_state":    "Action completed; tension hangs in the air.",
					"sound":        "Dialogue beat or crisp foley accent marking the turn.",
					"continuity":   "Keep hand props, eyeline direction, and lighting ratio consistent with Shot 010.",
					"transition":   "Cut immediately after the decisive beat.",
				},
				{
					"scene":        "03 · Resolution",
					"story_status": "proposed",
					"title":        "Resolution & aftermath",
					"duration":     5,
					"purpose":      "Confirm cause and effect and let the audience feel the new equilibrium.",
					"composition":  "Medium-wide framing showing both the character and the changed state of the space.",
					"start_state":  "Matches the physical ending state of Shot 020.",
					"action":       "A small settling gesture or held gaze that lets the consequence register.",
					"camera":       "Steady composed frame holding long enough for the ending beat to land.",
					"end_state":    "Resolved tableau ready to cut to the next scene.",
					"sound":        "Ambient tail settles back into quiet room tone.",
					"continuity":   "Verify every prop moved during the Turn remains in its new position.",
					"transition":   "Hold two beats, then cut or fade.",
				},
			},
		}),
	},
	{
		ID:          "music-video",
		Title:       "Music Video Starter",
		Subtitle:    "3 shots · 9:16 · Music Video",
		Badges:      []string{"3 shots", "9:16", "Music Video"},
		Description: "Pre-enabled Music Video mode in vertical 9:16 with Verse / Chorus / Bridge beats ready for WAV upload & loudness analysis.",
		ButtonLabel: "Start Music Video",
		Beats: []onboardingBeat{
			{Title: "Verse · Opening hook", Duration: 8},
			{Title: "Chorus · Peak movement", Duration: 8},
			{Title: "Bridge · Visual shift", Duration: 8},
		},
		TemplateJSON: mustMarshalStarterTemplate(map[string]any{
			"template_kind":         "storyboard-project-v1",
			"title":                 "Music Video Starter",
			"brief":                 "Vertical 9:16 music video board pre-configured for Verse, Chorus, and Bridge. Upload a PCM WAV soundtrack in Music & lyrics to generate LUFS loudness metrics and beat markers.",
			"aspect":                "9:16",
			"music_video":           true,
			"look":                  "Bold vertical 9:16 framing with distinct color and lighting temperature shifts between Verse, Chorus, and Bridge.",
			"continuity":            "Keep performer silhouette, wardrobe accents, and rhythm energy coherent across section cuts.",
			"lyrics":                "[Verse]\nQuiet frame before the beat drops in\n\n[Chorus]\nFull motion right on the downbeat\n\n[Bridge]\nHold the silhouette and let the lights breathe",
			"episode_notes":         "Attach a WAV track under Music & lyrics to inspect ITU-R BS.1770-4 LUFS/dBTP loudness, detected transient beats, and rough section assemblies.",
			"runtime_limit_seconds": 180,
			"references":            []any{},
			"shots": []map[string]any{
				{
					"scene":        "Verse",
					"story_status": "proposed",
					"title":        "Verse · Opening hook",
					"duration":     8,
					"purpose":      "Introduce the performer and visual mood while building anticipation into the chorus.",
					"composition":  "Vertical 9:16 medium portrait with strong leading lines and negative space above for visual rhythm.",
					"start_state":  "Performer enters frame on bar 1 under cool intimate lighting.",
					"action":       "Measured performance delivery synced to the verse pocket, building subtly toward bar 4.",
					"camera":       "Slow steady push-in toward eye level.",
					"end_state":    "Close framing poised right before the chorus downbeat.",
					"sound":        "Verse vocal and sparse percussion.",
					"continuity":   "Anchor wardrobe palette and key light angle before the chorus energy shift.",
					"transition":   "Hard cut directly on the chorus downbeat.",
				},
				{
					"scene":        "Chorus",
					"story_status": "proposed",
					"title":        "Chorus · Peak movement",
					"duration":     8,
					"purpose":      "Deliver maximum kinetic and visual payoff on the song's hook.",
					"composition":  "Dynamic 9:16 full-body vertical frame giving room for choreography and bold rim light.",
					"start_state":  "High-energy downbeat pose illuminated by warm accent lighting.",
					"action":       "Full-body chorus choreography and expressive camera-facing performance hitting the main transients.",
					"camera":       "Energetic tracking arc matching the tempo.",
					"end_state":    "Peak gesture held at the final bar of the hook.",
					"sound":        "Full mix chorus with strong kick/snare transients.",
					"continuity":   "Match performer wardrobe while elevating lighting contrast and movement scale.",
					"transition":   "Whip-cut or light flash into the bridge.",
				},
				{
					"scene":        "Bridge",
					"story_status": "proposed",
					"title":        "Bridge · Visual shift",
					"duration":     8,
					"purpose":      "Create visual contrast and breathing room before the final return.",
					"composition":  "Atmospheric 9:16 silhouette or profile composition with sculpted backlight.",
					"start_state":  "Movement slows into a suspended, half-time visual beat.",
					"action":       "Minimal deliberate turn toward lens as lighting color shifts cleanly across the frame.",
					"camera":       "Smooth controlled pull-back revealing the full vertical space.",
					"end_state":    "Performer locks eyes with camera ready for the final drop.",
					"sound":        "Stripped-back bridge instrumentation swelling into the final hit.",
					"continuity":   "Echo a recurring prop or color accent from the Verse to tie the arc together.",
					"transition":   "Cut on the final transient.",
				},
			},
		}),
	},
}

func (w workspacePage) welcomeOnboarding() gosx.Node {
	cards := make([]gosx.Node, 0, len(studioOnboardingStarters))
	for _, starter := range studioOnboardingStarters {
		badges := make([]gosx.Node, 0, len(starter.Badges))
		for _, b := range starter.Badges {
			badges = append(badges, cls("span", "starter-badge", txt(b)))
		}
		beats := make([]gosx.Node, 0, len(starter.Beats))
		for i, beat := range starter.Beats {
			beats = append(beats, el("li",
				el("span", txt(fmt.Sprintf("%02d · %s", i+1, beat.Title))),
				cls("span", "starter-beat-dur", txt(fmt.Sprintf("%.0fs", beat.Duration))),
			))
		}
		form := el("form",
			attrs("method", "post", "action", "/create", "data-onboarding-starter", starter.ID),
			hidden("csrf", w.csrf),
			hidden("view", "board"),
			hidden("template", starter.TemplateJSON),
			el("button", attrs("type", "submit", "class", "button primary"), txt(starter.ButtonLabel)),
		)
		cards = append(cards, cls("article", "starter-card",
			attrs("data-starter-card", starter.ID),
			cls("div", "starter-meta", gosx.Fragment(badges...)),
			el("h2", txt(starter.Title)),
			cls("p", "fine", txt(starter.Subtitle)),
			el("p", txt(starter.Description)),
			cls("ul", "starter-beats", gosx.Fragment(beats...)),
			form,
		))
	}
	return cls("section", "paper welcome",
		attrs("data-onboarding-welcome", "true"),
		cls("div", "onboarding-hero",
			cls("p", "eyebrow", txt("FROM AN IDEA TO A SEQUENCE")),
			el("h1", txt("A place for your next story.")),
			el("p", txt("Start immediately with a ready-to-block studio template below, or open “＋ A new story” to create a blank storyboard from scratch.")),
		),
		cls("div", "onboarding-grid", gosx.Fragment(cards...)),
	)
}
