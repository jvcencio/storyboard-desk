package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

const (
	previewEdge       = 768
	previewMaxBytes   = 24 << 20
	previewMaxEntries = 192
)

type imagePreview struct {
	data []byte
	mime string
}

type previewEntry struct {
	path string
	info os.FileInfo
	imagePreview
}

// Each workspace keeps a bounded set of recent encoded grid images in RAM.
// Every lookup first opens the original through the usual media checks. No
// derivatives, indexes, or cache folders live beside the user's media.
type gridPreviews struct {
	mu      sync.Mutex
	entries []previewEntry
	size    int
	workers chan struct{}
	pending map[string]chan struct{}
}

func (c *gridPreviews) get(ctx context.Context, key string, f *os.File, info os.FileInfo) imagePreview {
	for {
		c.mu.Lock()
		if c.workers == nil {
			c.workers = make(chan struct{}, 2)
			c.pending = make(map[string]chan struct{})
		}
		for i, entry := range c.entries {
			if entry.path != key {
				continue
			}
			copy(c.entries[i:], c.entries[i+1:])
			last := len(c.entries) - 1
			if sameRegularFile(entry.info, info) {
				c.entries[last] = entry
				c.mu.Unlock()
				return entry.imagePreview
			}
			c.entries[last] = previewEntry{}
			c.entries = c.entries[:last]
			c.size -= len(entry.data)
			break
		}
		if wait := c.pending[key]; wait != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return imagePreview{}
			case <-wait:
				continue
			}
		}
		c.pending[key] = make(chan struct{})
		c.mu.Unlock()
		break
	}
	defer func() {
		c.mu.Lock()
		close(c.pending[key])
		delete(c.pending, key)
		c.mu.Unlock()
	}()
	select {
	case <-ctx.Done():
		return imagePreview{}
	case c.workers <- struct{}{}:
	}
	defer func() { <-c.workers }()
	preview := makeGridPreview(ctx, f, info)
	now, err := f.Stat()
	if err != nil || ctx.Err() != nil || info.Size() != now.Size() || !info.ModTime().Equal(now.ModTime()) {
		return imagePreview{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for len(c.entries) >= previewMaxEntries || c.size+len(preview.data) > previewMaxBytes {
		c.size -= len(c.entries[0].data)
		c.entries[0] = previewEntry{}
		c.entries = c.entries[1:]
	}
	c.entries = append(c.entries, previewEntry{key, info, preview})
	c.size += len(preview.data)
	return preview
}

// Fallback uses the untouched file. Decode only common still formats within
// a fixed budget, including when a file is mislabeled or lacks metadata.
func makeGridPreview(ctx context.Context, f *os.File, info os.FileInfo) imagePreview {
	return makeStillPreview(ctx, f, info, previewEdge, "")
}

// A portable sheet always checks the exact bytes it decodes and re-encodes
// even the smallest image. Never embed an original with private metadata.
func makeStillPreview(ctx context.Context, f *os.File, info os.FileInfo, edge int, expected string) imagePreview {
	if ctx.Err() != nil || info.Size() > 48<<20 || info.Size() <= 0 {
		return imagePreview{}
	}
	var config func(io.Reader) (image.Config, error)
	var decode func(io.Reader) (image.Image, error)
	switch strings.ToLower(filepath.Ext(info.Name())) {
	case ".jpg", ".jpeg":
		config, decode = jpeg.DecodeConfig, jpeg.Decode
	case ".png":
		config, decode = png.DecodeConfig, png.Decode
	case ".webp":
		config, decode = webp.DecodeConfig, webp.Decode
	default:
		return imagePreview{}
	}
	// A single bounded read makes the header check and decode refer to the
	// same bytes even if another editor updates a file during inspection.
	data := make([]byte, info.Size())
	if _, err := f.ReadAt(data, 0); err != nil {
		return imagePreview{}
	}
	if expected != "" {
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != expected {
			return imagePreview{}
		}
	}
	size, err := config(bytes.NewReader(data))
	if err != nil || size.Width <= 0 || size.Height <= 0 || max(size.Width, size.Height) > 8192 || int64(size.Width)*int64(size.Height) > 20_000_000 || expected == "" && max(size.Width, size.Height) <= edge {
		return imagePreview{}
	}
	// Preserve the browser's orientation handling and animated formats.
	head := data[:min(len(data), 65536)]
	for _, marker := range []string{"Exif\x00\x00", "eXIf", "EXIF", "acTL", "ANIM"} {
		if bytes.Contains(head, []byte(marker)) {
			return imagePreview{}
		}
	}
	if ctx.Err() != nil {
		return imagePreview{}
	}
	src, err := decode(bytes.NewReader(data))
	if err != nil || ctx.Err() != nil || src.Bounds().Size() != image.Pt(size.Width, size.Height) {
		return imagePreview{}
	}
	long := max(size.Width, size.Height)
	scale := func(n int) int { return min(n, max(1, (n*edge+long/2)/long)) }
	dst := image.NewRGBA(image.Rect(0, 0, scale(size.Width), scale(size.Height)))
	op := draw.Src
	if expected != "" {
		draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		op = draw.Over
	}
	draw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), op, nil)
	if ctx.Err() != nil {
		return imagePreview{}
	}
	var buf bytes.Buffer
	mime := "image/jpeg"
	if dst.Opaque() {
		err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 87})
	} else {
		mime = "image/png"
		encoder := png.Encoder{CompressionLevel: png.BestSpeed}
		err = encoder.Encode(&buf, dst)
	}
	if err != nil || buf.Len() > previewMaxBytes {
		return imagePreview{}
	}
	return imagePreview{buf.Bytes(), mime}
}
