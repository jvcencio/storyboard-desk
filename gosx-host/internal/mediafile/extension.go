// Package mediafile shares the import type rules between the browser and
// server. The server also checks the actual file contents during import.
package mediafile

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

func Extension(kind, filename string) (string, error) {
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(filename, "\\", "/")))
	var allowed []string
	switch kind {
	case "sketch", "keyframe", "reference":
		allowed = []string{".png", ".jpg", ".jpeg", ".webp"}
	case "clip":
		allowed = []string{".mp4", ".mov", ".webm"}
	case "soundtrack":
		allowed = []string{".wav"}
	default:
		return "", fmt.Errorf("choose sketch, keyframe, clip or reference")
	}
	if !slices.Contains(allowed, ext) {
		return "", fmt.Errorf("unsupported media extension")
	}
	return ext, nil
}
