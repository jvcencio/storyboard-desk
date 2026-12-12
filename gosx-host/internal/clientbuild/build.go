// Package clientbuild packages Go-WASM application code and upstream GoSX loaders
// through `gosx build --go-wasm-only --runtime-chunks=...`.
package clientbuild

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/andybalholm/brotli"
	"m31labs.dev/gosx/buildmanifest"
)

var studioRuntimeChunks = []string{
	"bootstrap-runtime",
	"patch",
	"bootstrap-feature-engines",
	"bootstrap-feature-controllers",
	"bootstrap-controller-input",
	"bootstrap-feature-workbench",
	"bootstrap-feature-motion-transport",
	"bootstrap-feature-scene3d",
	"bootstrap-feature-scene3d-command",
	"bootstrap-feature-scene3d-hydrate",
	"bootstrap-feature-scene3d-zoom",
	"bootstrap-feature-scene3d-webgl",
	"bootstrap-feature-scene3d-webgpu",
	"bootstrap-feature-scene3d-selena-lighting",
	"bootstrap-feature-scene3d-data-texture",
	"bootstrap-feature-scene3d-ribbon",
	"bootstrap-feature-scene3d-text-atlas",
	"bootstrap-feature-scene3d-html-surface",
	"bootstrap-feature-scene3d-overlay-dom",
	"bootstrap-feature-scene3d-dom-regions",
	"bootstrap-feature-scene3d-control-forms",
	"bootstrap-feature-scene3d-postfx-webgpu",
	"bootstrap-feature-scene3d-postfx-webgl",
	"bootstrap-feature-scene3d-depthfx",
	"bootstrap-feature-scene3d-timeline",
}

func Build(module string) error {
	metadata := exec.Command("go", "list", "-m", "-json", "m31labs.dev/gosx")
	metadata.Dir = module
	output, err := metadata.Output()
	if err != nil {
		return fmt.Errorf("resolve pinned GoSX: %w", err)
	}
	var sdk struct{ Dir, Version string }
	if err = json.Unmarshal(output, &sdk); err != nil {
		return err
	}
	if sdk.Dir == "" || sdk.Version == "" {
		return fmt.Errorf("the editor requires a versioned GoSX dependency")
	}
	root := filepath.Join(module, "clientassets", "generated")

	// Stage Go-WASM and cached GoSX runtime chunks directly through gosx build.
	command := exec.Command(
		"go", "tool", "gosx", "build",
		"--go-wasm-only",
		"--runtime-chunks="+strings.Join(studioRuntimeChunks, ","),
		"--prod",
		"--output", root,
		".",
	)
	command.Dir, command.Stdout, command.Stderr = module, os.Stdout, os.Stderr
	if err = command.Run(); err != nil {
		return fmt.Errorf("build Go editor runtime: %w", err)
	}
	manifest, err := buildmanifest.Load(filepath.Join(root, "build.json"))
	if err != nil {
		return err
	}
	manifest.SourceRoot = ""

	// Ensure BestCompression brotli/gzip sidecars on Go-WASM and any runtime shim
	// without prebuilt sidecars.
	for bucket, assets := range assetGroups(manifest) {
		brotliQuality := 9
		if bucket == "go-wasm" {
			brotliQuality = brotli.BestCompression
		}
		for _, asset := range assets {
			path := filepath.Join(root, "assets", bucket, asset.File)
			if bucket != "go-wasm" && asset.BrotliSize > 0 && asset.GzipSize > 0 {
				if _, err := os.Stat(path + ".br"); err == nil {
					if _, err := os.Stat(path + ".gz"); err == nil {
						continue
					}
				}
			}
			gzSize, brSize, err := writeCompressedSidecars(path, brotliQuality)
			if err != nil {
				return err
			}
			for name, candidate := range manifest.GoWASM {
				if candidate.File == asset.File {
					candidate.GzipSize, candidate.BrotliSize = gzSize, brSize
					manifest.GoWASM[name] = candidate
				}
			}
			for _, candidate := range editorRuntimeAssets(manifest) {
				if candidate.File == asset.File {
					candidate.GzipSize, candidate.BrotliSize = gzSize, brSize
				}
			}
			for name, candidate := range manifest.Runtime.Features {
				if candidate.File == asset.File {
					candidate.GzipSize, candidate.BrotliSize = gzSize, brSize
					manifest.Runtime.Features[name] = candidate
				}
			}
		}
	}

	license, err := os.ReadFile(filepath.Join(sdk.Dir, "LICENSE"))
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(root, "GoSX-LICENSE.txt"), license, 0644); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(root, "build.json"), append(encoded, '\n'), 0644); err != nil {
		return err
	}

	current := map[string]bool{}
	for bucket, assets := range assetGroups(manifest) {
		for _, asset := range assets {
			current[filepath.Join(bucket, asset.File)] = true
		}
	}
	for _, bucket := range []string{"runtime", "go-wasm"} {
		entries, err := os.ReadDir(filepath.Join(root, "assets", bucket))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			base := entry.Name()
			base = strings.TrimSuffix(base, ".br")
			base = strings.TrimSuffix(base, ".gz")
			if !current[filepath.Join(bucket, base)] {
				_ = os.Remove(filepath.Join(root, "assets", bucket, entry.Name()))
			}
		}
	}
	return nil
}

func writeCompressedSidecars(path string, brotliQuality int) (gzSize, brSize int64, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, err
	}
	out, err := os.Create(path + ".br")
	if err != nil {
		return 0, 0, err
	}
	br := brotli.NewWriterLevel(out, brotliQuality)
	_, err = br.Write(data)
	if e := br.Close(); err == nil {
		err = e
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		return 0, 0, err
	}
	out, err = os.Create(path + ".gz")
	if err != nil {
		return 0, 0, err
	}
	z, _ := gzip.NewWriterLevel(out, gzip.BestCompression)
	_, err = z.Write(data)
	if e := z.Close(); err == nil {
		err = e
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		return 0, 0, err
	}
	gzInfo, err := os.Stat(path + ".gz")
	if err != nil {
		return 0, 0, err
	}
	brInfo, err := os.Stat(path + ".br")
	if err != nil {
		return 0, 0, err
	}
	return gzInfo.Size(), brInfo.Size(), nil
}

func assetGroups(m *buildmanifest.Manifest) map[string][]buildmanifest.HashedAsset {
	groups := map[string][]buildmanifest.HashedAsset{"runtime": {}}
	for _, asset := range editorRuntimeAssets(m) {
		if asset.File != "" {
			groups["runtime"] = append(groups["runtime"], *asset)
		}
	}
	for _, asset := range m.GoWASM {
		groups["go-wasm"] = append(groups["go-wasm"], asset)
	}
	for _, asset := range m.Runtime.Features {
		groups["runtime"] = append(groups["runtime"], asset)
	}
	return groups
}

func editorRuntimeAssets(m *buildmanifest.Manifest) []*buildmanifest.HashedAsset {
	return []*buildmanifest.HashedAsset{
		&m.Runtime.StandardGoWASMExec,
		&m.Runtime.BootstrapRuntime,
		&m.Runtime.BootstrapFeatureEngines,
		&m.Runtime.BootstrapFeatureControllers,
		&m.Runtime.BootstrapControllerInput,
		&m.Runtime.Patch,
		&m.Runtime.BootstrapFeatureScene3D,
		&m.Runtime.BootstrapFeatureScene3DCommand,
		&m.Runtime.BootstrapFeatureScene3DHydrate,
		&m.Runtime.BootstrapFeatureScene3DZoom,
		&m.Runtime.BootstrapFeatureScene3DWebGL,
		&m.Runtime.BootstrapFeatureScene3DWebGPU,
		&m.Runtime.BootstrapFeatureScene3DSelenaLighting,
		&m.Runtime.BootstrapFeatureScene3DDataTexture,
		&m.Runtime.BootstrapFeatureScene3DTextAtlas,
		&m.Runtime.BootstrapFeatureScene3DPostFXWebGPU,
		&m.Runtime.BootstrapFeatureScene3DPostFXWebGL,
		&m.Runtime.BootstrapFeatureScene3DDepthFX,
		&m.Runtime.BootstrapFeatureScene3DTimeline,
	}
}
