package main

import (
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
)

type storyboardImage struct {
	Key, Label, URL, SHA256 string
}

type storyboardImages []storyboardImage

func projectImages(project ProjectDocument, current string) storyboardImages {
	var here, other storyboardImages
	for _, row := range cloudImages(project) {
		rel := shotText(row, "path")
		if !fs.ValidPath(rel) || strings.Contains(rel, "\\") || !shareablePreview(rel) || shotText(row, "binned_at") != "" {
			continue
		}
		owner, id := shotText(row, "shot_id"), shotText(row, "id")
		key := "ref/" + id
		if owner != "" {
			key = "shot/" + owner + "/" + id
		}
		label := shotText(row, "label")
		if filename := shotText(row, "original_name"); filename != "" {
			label += " · " + filename
		}
		image := storyboardImage{key, label, mediaURL(shotText(project, "id"), rel), shotText(row, "sha256")}
		if owner == current {
			here = append(here, image)
		} else {
			other = append(other, image)
		}
	}
	return append(here, other...)
}

func (images storyboardImages) lookup(key string) (storyboardImage, bool) {
	for _, image := range images {
		if image.Key == key {
			return image, true
		}
	}
	return storyboardImage{}, false
}

func (s *blockingShader) textureSources(project ProjectDocument, sid string) ([]ProjectDocument, error) {
	if s == nil || len(s.Textures) == 0 {
		return nil, nil
	}
	images := projectImages(project, sid)
	var sources []ProjectDocument
	for _, name := range slices.Sorted(maps.Keys(s.Textures)) {
		image, ok := images.lookup(s.Textures[name])
		if !ok {
			return nil, fmt.Errorf("The storyboard image for %q is unavailable. Choose a replacement", name)
		}
		sources = append(sources, ProjectDocument{"parameter": rawValue(name), "image": rawValue(image.Key), "label": rawValue(image.Label), "sha256": rawValue(image.SHA256)})
	}
	return sources, nil
}

var textureName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func selectedTextureStudy(shot ProjectDocument) string {
	sketch := selectedAsset(shot, "sketch")
	if len(list(object(sketch, "blocking_study"), "texture_sources")) != 0 {
		return shotText(sketch, "id")
	}
	return ""
}

func textureRowPrefix(i int) string { return fmt.Sprintf("texture.%d.", i) }

// Each row posts its own name and source. Empty choices unbind a parameter.
func readTextureRows(values map[string]string) (map[string]string, error) {
	var textures map[string]string
	for field, key := range values {
		if key == "" || !strings.HasPrefix(field, "texture.") || !strings.HasSuffix(field, ".image") {
			continue
		}
		name := strings.TrimSpace(values[strings.TrimSuffix(field, "image")+"name"])
		if !textureName.MatchString(name) {
			return nil, fmt.Errorf("Enter the Selena parameter name for each selected image")
		}
		if _, exists := textures[name]; exists {
			return nil, fmt.Errorf("Choose one image for the texture parameter %q", name)
		}
		if textures == nil {
			textures = make(map[string]string)
		}
		textures[name] = key
	}
	return textures, nil
}

func textureFields(fields map[string]string, textures map[string]string) {
	for i, name := range slices.Sorted(maps.Keys(textures)) {
		prefix := textureRowPrefix(i)
		fields[prefix+"name"], fields[prefix+"image"] = name, textures[name]
	}
}

func textureEditor(form FormView, fields map[string]string, images storyboardImages) gosx.Node {
	values := fields
	if form.Rejected != nil {
		values = form.Rejected.Values
	}
	indexes := []int{}
	for key := range values {
		if rest, ok := strings.CutPrefix(key, "texture."); ok {
			if idx, ok := strings.CutSuffix(rest, ".name"); ok {
				if i, err := strconv.Atoi(idx); err == nil && i >= 0 {
					indexes = append(indexes, i)
				}
			}
		}
	}
	if len(indexes) == 0 {
		indexes = append(indexes, 0)
	}
	slices.Sort(indexes)
	var rows []any
	for _, i := range indexes {
		prefix := textureRowPrefix(i)
		name, selected := values[prefix+"name"], values[prefix+"image"]
		if name == "" && i == 0 && form.Rejected == nil {
			name = "storyboard"
		}
		opts := []any{attrs("name", prefix+"image", "data-texture-image", "true"), el("option", attrs("value", ""), txt("Choose an image"))}
		for _, image := range images {
			a := attrs("value", image.Key)
			if selected == image.Key {
				a = append(a, attrs("selected", "selected")...)
			}
			opts = append(opts, el("option", a, txt(image.Label)))
		}
		if _, ok := images.lookup(selected); selected != "" && !ok {
			opts = append(opts, el("option", attrs("value", selected, "selected", "selected"), txt("Image unavailable — choose a replacement")))
		}
		rows = append(rows, cls("div", "texture-binding",
			el("label", txt("Texture parameter"), el("input", attrs("type", "text", "name", prefix+"name", "value", name, "placeholder", "storyboard", "data-texture-name", "true", "spellcheck", "false"))),
			el("label", txt("Storyboard image"), el("select", opts...))))
	}
	return cls("fieldset", "shader-textures", el("legend", txt("Image textures")), cls("div", "texture-bindings", fragment(rows...)),
		el("button", attrs("type", "button", "class", "button secondary", "data-add-texture", "true"), txt("Add binding")))
}
