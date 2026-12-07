package main

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/scene"
	"m31labs.dev/selena/bindings"
)

const blockingShaderLimit = 32 << 10

type blockingShader struct {
	Target   string            `json:"target"`
	Source   string            `json:"source"`
	Textures map[string]string `json:"textures,omitempty"`
}

var shaderTargets = []blockingChoice{
	{"frame", "Whole frame", ""}, {"floor", "Stage floor", ""}, {"actors", "Actors", ""},
}

//go:embed shaders/sunset.sel
var sunsetShader string

//go:embed shaders/storyboard.sel
var storyboardShader string

//go:embed shaders/audio_reactive.sel
var audioReactiveShader string

func init() {
	sunsetShader = strings.ReplaceAll(sunsetShader, "\r\n", "\n")
	storyboardShader = strings.ReplaceAll(storyboardShader, "\r\n", "\n")
	audioReactiveShader = strings.ReplaceAll(audioReactiveShader, "\r\n", "\n")
}

func (s *blockingShader) active() bool { return s != nil && s.Source != "" }

func (s *blockingShader) compile(images storyboardImages) (scene.CustomMaterial, error) {
	options := scene.SelenaMaterialOptions{
		Standard: scene.StandardMaterial{Color: "#ac9d97", Roughness: 1},
		Modules:  []string{"shapes", "procedural", "effects", "brdf", "normals", "sky", "surface", "lighting"},
	}
	m, layout, err := scene.CompileSelenaMaterial([]byte(s.Source), options)
	if err != nil {
		return m, err
	}
	if layout.Kind != bindings.SurfaceKindMesh && layout.Kind != bindings.SurfaceKindSurface {
		return m, fmt.Errorf("Choose a mesh material with surface(geo) returning color, vec4, or Surface")
	}
	options.Uniforms = map[string]any{}
	imageParams := map[string]bool{}
	for _, texture := range layout.Textures {
		if texture.Engine != "" {
			continue
		}
		if texture.Name == "spectrum" && texture.Dimension == "2d" && texture.Format == "r16float" {
			options.Uniforms[texture.Name] = scene.DataTextureRef("spectrum")
			continue
		}
		if texture.Dimension != "2d" || (texture.Format != "" && texture.Format != "rgba8unorm") {
			return m, fmt.Errorf("Texture %q needs an ordinary texture2d to use a storyboard image", texture.Name)
		}
		key := s.Textures[texture.Name]
		if key == "" {
			return m, fmt.Errorf("Choose a storyboard image for texture parameter %q", texture.Name)
		}
		image, ok := images.lookup(key)
		if !ok {
			return m, fmt.Errorf("The image for %q is unavailable. Choose another storyboard image", texture.Name)
		}
		if layout.Kind == bindings.SurfaceKindSurface {
			options.Uniforms[texture.Name] = scene.SelenaTexture{URL: image.URL, ColorSpace: scene.TextureColorSpaceSRGB}
		} else {
			options.Uniforms[texture.Name] = image.URL
		}
		imageParams[texture.Name] = true
	}
	for name := range s.Textures {
		if !imageParams[name] {
			return m, fmt.Errorf("The material has no image parameter %q. Rename the binding or clear its image", name)
		}
	}
	if len(options.Uniforms) > 0 {
		m, _, err = scene.CompileSelenaMaterial([]byte(s.Source), options)
		return m, err
	}
	return m, nil
}

func shaderEditor(form FormView, fields map[string]string, images storyboardImages) gosx.Node {
	name := "shader_source"
	source := form.value(name, fields[name])
	open := attrs()
	if source != "" || form.fieldError(name) != "" {
		open = attrs("open", "open")
	}
	example := attrs("type", "button", "class", "button secondary", "data-shader-example", sunsetShader)
	imageExample := attrs("type", "button", "class", "button secondary", "data-shader-example", storyboardShader, "data-image-example", "true")
	audioExample := attrs("type", "button", "class", "button secondary", "data-shader-example", audioReactiveShader, "data-audio-example", "true")
	if strings.TrimSpace(source) != "" {
		example = append(example, attrs("disabled", "disabled")...)
		audioExample = append(audioExample, attrs("disabled", "disabled")...)
	}
	if len(images) == 0 || strings.TrimSpace(source) != "" {
		imageExample = append(imageExample, attrs("disabled", "disabled")...)
	}
	return el("details", attrs("class", "blocking-shader"), open, el("summary", txt("Selena shader")),
		blockingSelect(form, "Apply to", "shader_target", fields["shader_target"], shaderTargets),
		form.label("Material source (.sel)", name, el("textarea", attrs("id", "shot-shader-source", "name", name, "rows", "11", "wrap", "off", "maxlength", strconv.Itoa(blockingShaderLimit), "spellcheck", "false", "autocapitalize", "off"), form.validationAttrs(name), txt(source))),
		el("label", txt("Open a .sel file"), el("input", attrs("type", "file", "accept", ".sel,text/plain", "data-shader-file", name, "data-byte-limit", strconv.Itoa(blockingShaderLimit))), el("span", attrs("role", "status"))),
		textureEditor(form, fields, images),
		el("div", attrs("class", "shader-actions"), el("button", example, txt("Insert sunset example")), el("button", imageExample, txt("Animate a storyboard image")),
			el("button", audioExample, txt("Insert audio-reactive example")),
			el("button", attrs("type", "button", "class", "button secondary", "data-shader-preview", "true"), txt("Preview in Camera")),
			el("button", attrs("type", "button", "class", "button secondary", "data-copy", "shot-shader-source"), txt("Copy source"))),
		el("output", attrs("data-shader-diagnostic", "true")),
		el("p", attrs("class", "fine"), txt("Edit the source to preview changes in Camera. Clear it to restore the stage.")))
}
