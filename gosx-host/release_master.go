package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"m31labs.dev/gosx"
)

var releaseRoles = []string{"Picture master", "Sound master", "Captions", "Thumbnail", "Credit artwork"}
var releaseExtensions = map[string][]string{"Picture master": {".mov", ".mp4", ".webm"}, "Sound master": {".wav", ".m4a", ".mp3"}, "Captions": {".srt", ".vtt"}, "Thumbnail": {".png", ".jpg", ".jpeg", ".webp"}, "Credit artwork": {".png", ".jpg", ".jpeg", ".webp"}}

func (s *ProjectStore) importReleaseFile(id string, rev int, role, name string, size int64, file io.Reader) (ProjectDocument, error) {
	ext := strings.ToLower(filepath.Ext(name))
	if !containsField(releaseExtensions[role], ext) {
		return nil, fmt.Errorf("choose a supported %s file", role)
	}
	return s.mutate(id, rev, func(p ProjectDocument) error {
		uid, e := newStorageID()
		if e != nil {
			return e
		}
		dir, e := projectDirectory(s.root, id)
		if e != nil {
			return e
		}
		defer dir.Close()
		rel := "media/releases/" + uid + ext
		hash, e := copyImportedFile(dir, rel, file, size)
		if e != nil {
			return e
		}
		if role == "Captions" {
			if size > 8<<20 {
				dir.Remove(rel)
				return fmt.Errorf("caption file is too large")
			}
			b, e := dir.ReadFile(rel)
			if e != nil {
				return e
			}
			if !utf8.Valid(b) || !strings.Contains(string(b), "-->") {
				dir.Remove(rel)
				return fmt.Errorf("choose UTF-8 captions with timed cues")
			}
		}
		rows := list(p, "release_files")
		for _, a := range rows {
			if shotText(a, "role") == role && shotText(a, "sha256") == hash {
				dir.Remove(rel)
				return errNoProjectChange
			}
		}
		row := ProjectDocument{"id": rawValue(uid), "role": rawValue(role), "path": rawValue(rel), "original_name": rawValue(filepath.Base(name)), "sha256": rawValue(hash), "bytes": rawValue(size)}
		p["release_files"] = rawValue(append(rows, row))
		return nil
	})
}
func (s *ProjectStore) saveRelease(id string, rev int, v url.Values) (ProjectDocument, error) {
	label, upload := strings.TrimSpace(v.Get("version")), strings.TrimSpace(v.Get("upload_url"))
	if label == "" || len(label) > 180 {
		return nil, fmt.Errorf("supply a release version")
	}
	if e := validateUploadURL(upload); e != nil {
		return nil, e
	}
	return s.recordReleaseVersion(id, rev, label, upload, v)
}
func validateUploadURL(upload string) error {
	if upload != "" {
		u, e := url.Parse(upload)
		if e != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return fmt.Errorf("enter a full upload URL")
		}
	}
	return nil
}
func (s *ProjectStore) linkRelease(id string, rev int, release, upload string) (ProjectDocument, error) {
	upload = strings.TrimSpace(upload)
	if upload == "" {
		return nil, fmt.Errorf("enter the published or private upload URL")
	}
	if err := validateUploadURL(upload); err != nil {
		return nil, err
	}
	return s.mutate(id, rev, func(p ProjectDocument) error {
		rows := list(p, "release_masters")
		for _, r := range rows {
			if shotText(r, "id") == release {
				r["upload_url"] = rawValue(upload)
				p["release_masters"] = rawValue(rows)
				return nil
			}
		}
		return fmt.Errorf("unknown release version")
	})
}
func (s *ProjectStore) recordReleaseVersion(id string, rev int, label, upload string, v url.Values) (ProjectDocument, error) {
	return s.mutate(id, rev, func(p ProjectDocument) error {
		releases := list(p, "release_masters")
		for _, r := range releases {
			if shotText(r, "version") == label {
				return fmt.Errorf("choose a distinct release version")
			}
		}
		var dependencies []ProjectDocument
		for _, role := range releaseRoles {
			key := v.Get(role)
			if key == "" && role != "Picture master" {
				continue
			}
			found := false
			for _, a := range list(p, "release_files") {
				if shotText(a, "id") == key && shotText(a, "role") == role {
					dependencies = append(dependencies, a)
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("choose a file for %s", role)
			}
		}
		uid, e := newStorageID()
		if e != nil {
			return e
		}
		basis := v.Get("basis")
		if basis != "" {
			ok := false
			for _, r := range list(p, "cut_review_history") {
				if shotText(r, "basis") == basis {
					ok = shotText(r, "decision") == "Approve revised cut"
				}
			}
			if !ok {
				return fmt.Errorf("choose a currently approved passage")
			}
		}
		row := ProjectDocument{"id": rawValue(uid), "version": rawValue(label), "upload_url": rawValue(upload), "revision": rawValue(rev), "passage_basis": rawValue(basis), "files": rawValue(dependencies), "at": rawValue(stamp())}
		p["release_masters"] = rawValue(append(releases, row))
		return nil
	})
}
func (s *ProjectStore) releasePackage(id, releaseID string) (string, error) {
	return s.exportPackage(id, "release", func(z *zip.Writer, dir *os.Root, p ProjectDocument) error {
		var master ProjectDocument
		for _, r := range list(p, "release_masters") {
			if shotText(r, "id") == releaseID {
				master = r
				break
			}
		}
		if master == nil {
			return fmt.Errorf("unknown release")
		}
		files := list(master, "files")
		if len(files) == 0 {
			return fmt.Errorf("release has no picture master")
		}
		for _, a := range files {
			rel := shotText(a, "path")
			role := shotText(a, "role")
			if !strings.HasPrefix(rel, "media/releases/") || !containsField(releaseRoles, role) {
				return fmt.Errorf("invalid release dependency")
			}
			if e := safeProjectPath(dir, rel, false); e != nil {
				return e
			}
			f, e := dir.Open(rel)
			if e != nil {
				return e
			}
			func() {
				defer f.Close()
				if e = verifiedFile(f, shotText(a, "sha256")); e != nil {
					return
				}
				name := "files/" + shotText(a, "id") + filepath.Ext(rel)
				a["archive_path"] = rawValue(name)
				var dst io.Writer
				dst, e = z.Create(name)
				if e == nil {
					_, e = io.Copy(dst, f)
				}
			}()
			if e != nil {
				return e
			}
		}
		master["files"] = rawValue(files)
		return zipText(z, "release.json", jsonText(master))
	})
}
func (w workspacePage) releasePanel() gosx.Node {
	rows := []any{el("h2", txt("Release masters"))}
	f := w.form("/upload")
	fields := append(f.controls(), attrs("enctype", "multipart/form-data"), hidden("kind", "release_file"), f.selectField("File role", "role", "Picture master", releaseRoles), el("label", txt("Release file"), el("input", attrs("type", "file", "name", "file", "required", "required"))), button("Attach file"))
	rows = append(rows, el("details", el("summary", txt("Attach release files")), el("form", fields...)))
	files := list(w.project, "release_files")
	if len(files) > 0 {
		f := w.form("/release-save")
		fields := append(f.controls(), f.field("Release version", "version", "", "text"), f.field("Upload URL (optional)", "upload_url", "", "url"))
		for _, role := range releaseRoles {
			opts := []any{attrs("name", role), el("option", attrs("value", ""), txt("Choose file"))}
			for _, a := range files {
				if shotText(a, "role") == role {
					opts = append(opts, el("option", attrs("value", shotText(a, "id")), txt(shotText(a, "original_name")+" · "+excerpt(shotText(a, "sha256"), 10))))
				}
			}
			fields = append(fields, el("label", txt(role), el("select", opts...)))
		}
		opts := []any{attrs("name", "basis"), el("option", attrs("value", ""), txt("No passage linked"))}
		passages := savedPassages(w.project)
		history := list(w.project, "cut_review_history")
		seen := map[string]bool{}
		for i := len(history) - 1; i >= 0; i-- {
			entry := history[i]
			basis := shotText(entry, "basis")
			if basis == "" || seen[basis] {
				continue
			}
			seen[basis] = true
			if shotText(entry, "decision") != "Approve revised cut" {
				continue
			}
			label := shotText(object(entry, "after"), "label") + " · " + excerpt(basis, 10)
			for _, c := range passages {
				if c.basis() == basis {
					label = c.Title
					break
				}
			}
			opts = append(opts, el("option", attrs("value", basis), txt(label)))
		}
		fields = append(fields, el("label", txt("Approved passage"), el("select", opts...)), button("Record release version"))
		rows = append(rows, el("form", fields...))
	}
	for _, r := range list(w.project, "release_masters") {
		names := []string{}
		for _, a := range list(r, "files") {
			names = append(names, shotText(a, "role")+" · "+shotText(a, "original_name"))
		}
		fields := w.controls("/release-package")
		fields = append(fields, hidden("release", shotText(r, "id")), button("Verify files and export package"))
		card := []any{el("h3", txt(shotText(r, "version"))), el("p", txt(strings.Join(names, " / "))), el("form", fields...)}
		if u := shotText(r, "upload_url"); u != "" {
			card = append(card, link("Recorded upload", u, "button secondary"))
		}
		form := w.form("/release-link")
		set := append(form.controls(), hidden("release", shotText(r, "id")), form.field("Private or public upload URL", "upload_url", shotText(r, "upload_url"), "url"), button("Save upload link"))
		card = append(card, el("details", el("summary", txt("Link this version to its upload")), el("form", set...)))
		rows = append(rows, el("article", card...))
	}
	return cls("section", "paper", rows...)
}

// Read the portable package on a second machine without extracting files or opening a project.
func verifyReleaseArchive(path string) (string, int, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return "", 0, err
	}
	defer z.Close()
	return verifyReleaseContents(&z.Reader)
}

func verifyReleaseContents(z *zip.Reader) (string, int, error) {
	files := map[string]*zip.File{}
	for _, f := range z.File {
		if files[f.Name] != nil {
			return "", 0, fmt.Errorf("duplicate release entry %q", f.Name)
		}
		files[f.Name] = f
	}
	manifest := files["release.json"]
	if manifest == nil || manifest.UncompressedSize64 > 1<<20 {
		return "", 0, fmt.Errorf("missing or oversized release manifest")
	}
	r, err := manifest.Open()
	if err != nil {
		return "", 0, err
	}
	data, err := io.ReadAll(io.LimitReader(r, 1<<20+1))
	r.Close()
	if err != nil {
		return "", 0, err
	}
	var master ProjectDocument
	if len(data) > 1<<20 || json.Unmarshal(data, &master) != nil || shotText(master, "version") == "" {
		return "", 0, fmt.Errorf("invalid release manifest")
	}
	dependencies := list(master, "files")
	if len(dependencies) == 0 || len(dependencies) > len(releaseRoles) || len(files) != len(dependencies)+1 {
		return "", 0, fmt.Errorf("release file inventory does not match its manifest")
	}
	roles := map[string]bool{}
	checked := map[string]bool{}
	for _, a := range dependencies {
		role, key := shotText(a, "role"), shotText(a, "archive_path")
		f := files[key]
		expected := "files/" + shotText(a, "id") + strings.ToLower(filepath.Ext(shotText(a, "original_name")))
		size := number(a, "bytes")
		if !preparedJobID.MatchString(shotText(a, "id")) || key != expected || roles[role] || checked[key] || !containsField(releaseExtensions[role], filepath.Ext(key)) || f == nil || size <= 0 || size > float64(maxUpload) || float64(f.UncompressedSize64) != size {
			return "", 0, fmt.Errorf("invalid or missing release dependency for %s", role)
		}
		roles[role], checked[key] = true, true
		in, e := f.Open()
		if e != nil {
			return "", 0, e
		}
		h := sha256.New()
		n, e := io.Copy(h, io.LimitReader(in, int64(size)+1))
		in.Close()
		if e != nil {
			return "", 0, e
		}
		if n != int64(size) || fmt.Sprintf("%x", h.Sum(nil)) != shotText(a, "sha256") {
			return "", 0, fmt.Errorf("%s fingerprint changed", role)
		}
	}
	if !roles["Picture master"] {
		return "", 0, fmt.Errorf("release has no picture master")
	}
	return shotText(master, "version"), len(dependencies), nil
}
