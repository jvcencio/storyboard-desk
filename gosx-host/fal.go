package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const falModel = "bytedance/seedance-2.5/us/reference-to-video"
const falQueue = "https://queue.fal.run/"
const falPlatform = "https://api.fal.ai/v1/models/"

type falProvider struct {
	model  string
	client *http.Client
	key    func() (string, error)
}

func newFalProvider() *falProvider {
	return &falProvider{model: falModel, client: &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, key: func() (string, error) {
		return planningKey(context.Background(), runtimeFalKey, "Storyboard Desk fal", "fal", "FAL_KEY")
	}}
}
func (p *falProvider) Ready() error { _, err := p.key(); return err }
func (p *falProvider) request(target string, body any, auth bool, limit int64) ([]byte, http.Header, error) {
	var input io.Reader
	method := "GET"
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, nil, err
		}
		method = "POST"
		input = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, target, input)
	if err != nil {
		return nil, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth {
		key, err := p.key()
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Authorization", "Key "+key)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("fal connection interrupted during %s", method)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("fal returned HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(b)) > limit {
		return nil, nil, fmt.Errorf("fal result exceeds the local size limit")
	}
	return b, resp.Header, nil
}
func (p *falProvider) json(target string, body any) (ProjectDocument, error) {
	b, headers, err := p.request(target, body, true, 2<<20)
	if err != nil {
		return nil, err
	}
	var d ProjectDocument
	if json.Unmarshal(b, &d) != nil || d == nil {
		return nil, fmt.Errorf("unrecognized fal response")
	}
	if units, err := strconv.ParseFloat(headers.Get("X-Fal-Billable-Units"), 64); err == nil && finite(units) && units >= 0 {
		d["sbd_billable_units"] = rawValue(units)
	}
	return d, nil
}
func (p *falProvider) Call(path string, body any, _ bool) (ProjectDocument, error) {
	parts := strings.SplitN(p.model, "/", 3)
	requests := falQueue + parts[0] + "/" + parts[1] + "/requests/"
	switch path {
	case "pricing":
		return p.json(falPlatform+"pricing?endpoint_id="+url.QueryEscape(p.model), nil)
	case "videos", "audio":
		if body == nil {
			return nil, fmt.Errorf("missing fal generation request")
		}
		reply, err := p.json(falQueue+p.model, body)
		if err != nil {
			return nil, err
		}
		return ProjectDocument{"id": reply["request_id"]}, nil
	}
	op, id, ok := strings.Cut(path, "/")
	if !ok || !remoteJobID.MatchString(id) {
		return nil, fmt.Errorf("invalid fal request ID")
	}
	switch op {
	case "usage":
		return p.json(requests+id, nil)
	case "billing":
		return p.json(falPlatform+"billing-events?request_id="+url.QueryEscape(id)+"&endpoint_id="+url.QueryEscape(p.model), nil)
	case "videos", "audio":
		raw, err := p.json(requests+id+"/status", nil)
		if err != nil {
			return nil, err
		}
		status := map[string]string{"IN_QUEUE": "pending", "IN_PROGRESS": "in_progress", "COMPLETED": "completed"}[shotText(raw, "status")]
		if shotText(raw, "error") != "" || shotText(raw, "error_type") != "" {
			status = "failed"
		}
		return ProjectDocument{"status": rawValue(status)}, nil
	}
	return nil, fmt.Errorf("unsupported fal operation")
}
func (p *falProvider) Download(id string) ([]byte, error) {
	if !remoteJobID.MatchString(id) {
		return nil, fmt.Errorf("invalid fal request ID")
	}
	raw, err := p.Call("usage/"+id, nil, true)
	if err != nil {
		return nil, err
	}
	field := "video"
	if voiceModel(p.model) {
		field = "audio"
	}
	u, err := url.Parse(shotText(object(raw, field), "url"))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !(u.Hostname() == "fal.media" || strings.HasSuffix(u.Hostname(), ".fal.media") || (field == "audio" && u.Hostname() == "storage.googleapis.com" && strings.HasPrefix(u.EscapedPath(), "/falserverless/"))) {
		return nil, fmt.Errorf("unexpected fal media location")
	}
	b, _, err := p.request(u.String(), nil, false, maxUpload)
	return b, err
}
func (c *CloudService) providerFor(model string) generationProvider {
	if voiceModel(model) {
		return c.voices[model]
	}
	if model == falModel {
		return c.fal
	}
	return c.provider
}

func falEntry() ProjectDocument {
	return ProjectDocument{"id": rawValue(falModel), "name": rawValue("fal · Seedance 2.5 US · reference video"), "supported_durations": rawValue([]int{4, 6, 8, 12}), "supported_aspect_ratios": rawValue([]string{"16:9", "9:16", "1:1"}), "supported_resolutions": rawValue([]string{"720p"})}
}
func (c *CloudService) ConnectFal(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.falConnected = false
	if _, err := c.store.Load(id); err != nil {
		return err
	}
	d, err := c.fal.Call("pricing", nil, true)
	if err != nil {
		return err
	}
	for _, r := range list(d, "prices") {
		if shotText(r, "endpoint_id") == falModel && strings.EqualFold(shotText(r, "currency"), "USD") && number(r, "unit_price") > 0 {
			c.falEntry = falEntry()
			c.falEntry["rate"] = rawValue(r)
			c.falConnected = true
			return nil
		}
	}
	return fmt.Errorf("fal pricing unavailable for the Seedance endpoint")
}

// The US endpoint publishes a 720p reference-only estimate of $0.5676/s.
// Prefer an unambiguous live unit price. Preserve the quote and rate for audit.
func falReserve(model ProjectDocument, seconds float64) float64 {
	r := object(model, "rate")
	cost := 0.5676 * seconds
	switch strings.ToLower(shotText(r, "unit")) {
	case "second", "seconds":
		cost = seconds * number(r, "unit_price")
	case "1000 tokens", "1k tokens", "1k video tokens":
		// Our 12-second 720p take returned 289 frames and 260.1 billable
		// units. Reserve the closing frame as well as the timed frames.
		frames := seconds*24 + 1
		cost = frames * (720 * 1280 / 1024.0 / 1000) * number(r, "unit_price")
	}
	return math.Ceil(cost*10000) / 10000
}
func (c *CloudService) dialogueRef(p, shot ProjectDocument, seconds float64) (ProjectDocument, []byte, error) {
	if audioFirst(p) {
		return c.sceneDialogueRef(p, shot, seconds)
	}
	track := object(p, "soundtrack")
	rel := shotText(track, "path")
	if strings.ToLower(filepath.Ext(rel)) != ".wav" || math.Abs(number(track, "duration_seconds")-seconds) > .1 {
		return nil, nil, fmt.Errorf("import a project dialogue WAV matching the requested %.0f seconds", seconds)
	}
	f, err := c.store.OpenMedia(shotText(p, "id"), rel)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 15000001))
	if err != nil {
		return nil, nil, err
	}
	if len(b) > 15000000 || len(b) < 44 {
		return nil, nil, fmt.Errorf("use a dialogue WAV under 15 MB")
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(b))
	if hash != shotText(track, "sha256") {
		return nil, nil, fmt.Errorf("dialogue bytes changed; import the WAV again")
	}
	return ProjectDocument{"id": rawValue("dialogue"), "role": rawValue("dialogue"), "title": rawOr(track, "original_name", filepath.Base(rel)), "path": rawValue(rel), "sha256": rawValue(hash)}, b, nil
}

func (c *CloudService) falBill(j ProjectDocument) error {
	id := shotText(j, "remote_id")
	model := shotText(j, "model")
	provider := c.providerFor(model)
	r, err := provider.Call("billing/"+id, nil, true)
	events := list(r, "billing_events")
	if err != nil || len(events) == 0 || boolean(r, "has_more") {
		// Inference-only keys can still read the queue result's billed units.
		// Keep a unit-derived estimate separate from the discounted invoice.
		rate := number(object(j, "rate"), "unit_price")
		if rate > 0 && shotText(j, "status") != "failed" {
			result, resultErr := provider.Call("usage/"+id, nil, true)
			if units, ok := result["sbd_billable_units"]; resultErr == nil && ok {
				value := rate * number(result, "sbd_billable_units")
				if finite(value) && value >= 0 {
					return c.update(j, ProjectDocument{"billable_units": units, "usage_cost_usd": rawValue(value)})
				}
			}
		}
		if err != nil {
			return fmt.Errorf("billing receipt unavailable: %w", err)
		}
		return fmt.Errorf("fal has not returned a complete billing receipt for this request")
	}
	total := 0.0
	for _, ev := range events {
		var cost float64
		if shotText(ev, "request_id") != id || shotText(ev, "endpoint_id") != model || nullJSON(ev["cost_total"]) || json.Unmarshal(ev["cost_total"], &cost) != nil || !finite(cost) || cost < 0 {
			return fmt.Errorf("unexpected fal billing record")
		}
		total += cost
	}
	return c.update(j, ProjectDocument{"actual_cost_usd": rawValue(total), "billing_source": rawValue("fal request billing events")})
}
func (c *CloudService) RefreshFalBill(project, jid string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return err
	}
	j := c.jobs[jid]
	if (shotText(j, "model") != falModel && !voiceModel(shotText(j, "model"))) || shotText(j, "project_id") != project || !cloudJobRuleFor(j).final || shotText(j, "remote_id") == "" {
		return fmt.Errorf("choose a finished fal request")
	}
	return c.falBill(j)
}
