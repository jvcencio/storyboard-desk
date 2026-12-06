package main

import (
	"bytes"
	"net/url"
	"strings"
	"testing"

	"m31labs.dev/gosx"
)

func TestStoryboardTextureBindingsAndGenerationInputs(t *testing.T) {
	f := newBlockingFixture(t)
	project, _ := f.load()
	png := blockingTestPoster(t, 20)
	importImage := func(kind, filename string) {
		t.Helper()
		var err error
		project, err = f.store.ImportMedia(f.id, f.sid, kind, filename, int64(len(png)), bytes.NewReader(png), documentRevision(project), filename, "")
		if err != nil {
			t.Fatal(err)
		}
	}
	importImage("keyframe", "layout.png")
	importImage("reference", "wardrobe.png")
	images := projectImages(project, f.sid)
	if len(images) < 2 {
		t.Fatal(images)
	}
	const shader = `material Painted {
		param plate : texture2d
		param detail : texture2d
		surface(geo) -> Surface {
			let c = mix(sample(plate, geo.uv).rgb, sample(detail, geo.uv).rgb, 0.3)
			return pbr(c, 0.75, 0.0)
		}
	}`
	withBindings := func(v url.Values) {
		v.Set("shader_target", "actors")
		v.Set("shader_source", shader)
		v.Set("texture.0.name", "plate")
		v.Set("texture.0.image", images[0].Key)
		v.Set("texture.1.name", "detail")
		v.Set("texture.1.image", images[len(images)-1].Key)
	}
	r := f.post("/blocking/save", withBindings)
	if r.Code != 303 {
		t.Fatalf("save: %d %s", r.Code, r.Body.String())
	}
	spec := f.scene()
	m, err := spec.Shader.compile(images)
	if err != nil {
		t.Fatal(err)
	}
	slots, _ := m.ShaderLayout["surfaceTextures"].([]map[string]any)
	if len(slots) != 2 {
		t.Fatalf("lit surface texture slots: %+v", slots)
	}
	for _, slot := range slots {
		image, ok := images.lookup(spec.Shader.Textures[slot["name"].(string)])
		if !ok || slot["uri"] != image.URL || slot["colorSpace"] != "srgb" {
			t.Fatal(slot)
		}
	}
	for _, tc := range []struct{ name, key, diagnostic string }{
		{"plate", images[0].Key, "Choose one image"}, {"detail", "", "Choose a storyboard image"}, {"detail", "/media/another/project.png", "unavailable"},
		{"typo", images[0].Key, "detail"},
	} {
		r := f.post("/blocking/save", func(v url.Values) {
			withBindings(v)
			v.Set("texture.1.name", tc.name)
			v.Set("texture.1.image", tc.key)
		})
		if r.Code != 400 || !strings.Contains(r.Body.String(), tc.diagnostic) {
			t.Fatalf("bad binding %q, %q: status %d", tc.name, tc.key, r.Code)
		}
	}
	if len(f.scene().Shader.Textures) != 2 {
		t.Fatal("invalid draft replaced the image bindings")
	}
	f.capture(png)
	if r := f.post("/blocking/sketch", nil); r.Code != 303 {
		t.Fatal("promote textured sketch", r.Code)
	}
	project, shot := f.load()
	selected := selectedTextureStudy(shot)
	if selected == "" {
		t.Fatal("no default generation reference")
	}
	_, input, err := (&CloudService{store: f.store}).input(project, selected)
	if err != nil || !bytes.Equal(input, png) {
		t.Fatal("generation reference differs from the captured frame", err)
	}
	page := workspacePage{project: project, shot: shot}
	generate, local := gosx.RenderHTML(page.generation()), gosx.RenderHTML(page.localDrawing())
	if !strings.Contains(generate, `value="`+selected+`" checked`) || !strings.Contains(local, `value="image" selected`) || !strings.Contains(local, `value="`+selected+`" selected`) {
		t.Fatal("the captured sketch is missing from the default generation inputs")
	}
	if legend := blockingLegend(shot); !strings.Contains(legend, "appearance reference") || !strings.Contains(legend, "visible image detail") {
		t.Fatal(legend)
	}
}
