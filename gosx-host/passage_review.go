package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"m31labs.dev/gosx"
)

const claudeReviewModel = "claude-fable-5-2"
const neonReviewModel = "google/gemini-4-neon"

type passageReader func(context.Context, *cutComparison, string, string, float64) (ProjectDocument, error)

func reviewConfig(model string, c *cutComparison) (name, evidence string, limit float64) {
	switch model {
	case claudeReviewModel:
		return "Claude Fable 5.2 · Extra", "Timecoded frame grids, shared audio cues", .35
	case neonReviewModel:
		return "Gemini 4 Neon · High", "Sound-on A/B, isolated shared audio, frame grids", math.Ceil((.135+float64(c.EndFrame-c.StartFrame)/float64(c.FPS)*.0015)*100) / 100
	}
	return "", "", 0
}
func reviewBasis(c *cutComparison, model string) string {
	return pythonDigest([]any{"passage-review-1", c.basis(), c.Question, c.Protect, c.Markers, c.PreviousNotes, model})
}
func (w workspacePage) passageReviews() gosx.Node {
	c := w.comparison
	if c == nil {
		return gosx.Node{}
	}
	rows := []any{el("h2", txt("Independent reviews")), el("p", txt(fmt.Sprintf("Project allowance $%.4f · committed $%.4f", number(w.cloudState, "allowance_usd"), number(w.cloudState, "committed_usd")))), link("Manage allowance", w.href("generate", c.ShotID), "button secondary")}
	if w.cloudError != "" {
		rows = append(rows, el("p", txt(w.cloudError)))
		return cls("section", "paper", rows...)
	}
	for _, model := range []string{claudeReviewModel, neonReviewModel} {
		name, evidence, limit := reviewConfig(model, c)
		basis := reviewBasis(c, model)
		rows = append(rows, el("h3", txt(name)), el("p", txt(evidence)))
		completed, pending := false, false
		for _, j := range list(w.cloudState, "jobs") {
			if shotText(j, "review_basis") != basis {
				continue
			}
			rows = append(rows, el("p", txt(cloudCostCaption(j))), el("p", txt(shotText(j, "message"))))
			if rid := shotText(j, "remote_id"); rid != "" {
				rows = append(rows, el("small", txt("Request "+rid)))
			}
			if shotText(j, "status") == "done" {
				completed = true
			}
			if verdict := shotText(j, "verdict"); verdict != "" {
				rows = append(rows, el("p", attrs("style", "white-space:pre-wrap"), txt(verdict)))
			}
			if cloudJobRuleFor(j).unfinished {
				pending = true
			}
		}
		if !completed && !pending && !w.labMode() {
			form := w.form("/passage-review")
			f := form.controls()
			f = append(f, hidden("model", model), hidden("basis", basis), form.field(fmt.Sprintf("Approve one review · reserve $%.4f", limit), "confirmed", "false", "checkbox"), button("Request review"))
			rows = append(rows, el("form", f...))
		}
	}
	rows = append(rows, w.receiptForm(c.basis()))
	return cls("section", "paper", rows...)
}

// Reserve before contacting the reviewer. A lost response retains its reservation.
// Each decision binds immutable picture/audio evidence and the exact question.
func (c *CloudService) reviewPassage(id, model, basis string, confirmed bool, run passageReader) error {
	if !confirmed {
		return fmt.Errorf("confirm the review reservation first")
	}
	cut, err := c.store.loadCutComparison(id)
	if err != nil {
		return err
	}
	if cut == nil || reviewBasis(cut, model) != basis {
		return fmt.Errorf("the comparison or question changed; reopen it")
	}
	name, evidence, limit := reviewConfig(model, cut)
	if name == "" {
		return fmt.Errorf("unknown reviewer")
	}
	if cut.ShotID != "" {
		p, e := c.store.Load(id)
		if e != nil {
			return e
		}
		s, e := findShot(p, cut.ShotID)
		if e != nil || shotText(comparisonAudio(p, s), "sha256") != cut.MasterSHA256 {
			return fmt.Errorf("the audio lock changed; prepare a new preview")
		}
	}
	f, err := c.store.OpenMedia(id, cut.previewPath())
	if err != nil {
		return err
	}
	defer f.Close()
	if err = verifiedFile(f, cut.PreviewSHA256); err != nil {
		return err
	}
	job, err := c.reserveReview(id, basis, model, evidence, limit, cut)
	if err != nil || job == nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	result, callErr := run(ctx, cut, model, f.Name(), limit)
	if result == nil {
		result = ProjectDocument{}
	}
	if callErr != nil {
		if shotText(result, "status") == "" {
			result["status"] = rawValue("unknown")
		}
		result["message"] = rawValue(callErr.Error())
	} else {
		result["status"] = rawValue("done")
		result["message"] = rawValue("Review complete")
	}
	result["ended_at"] = rawValue(stamp())
	c.mu.Lock()
	defer c.mu.Unlock()
	if err = c.update(job, result); err != nil {
		return err
	}
	return callErr
}
func (c *CloudService) reserveReview(id, basis, model, evidence string, limit float64, cut *cutComparison) (ProjectDocument, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return nil, err
	}
	for _, j := range c.jobs {
		if shotText(j, "project_id") == id && shotText(j, "review_basis") == basis {
			if shotText(j, "status") == "done" {
				return nil, nil
			}
			if cloudJobRuleFor(j).unfinished {
				return nil, fmt.Errorf("this review already has a pending receipt")
			}
		}
	}
	conf, err := c.config(id)
	if err != nil {
		return nil, err
	}
	if exceedsAllowance(c.spent(id)+limit, number(conf, "allowance_usd")) {
		return nil, fmt.Errorf("the review exceeds the remaining project allowance")
	}
	jid, err := newStorageID()
	if err != nil {
		return nil, err
	}
	provider := "Anthropic"
	if model == neonReviewModel {
		provider = "OpenRouter"
	}
	j := ProjectDocument{"id": rawValue(jid), "kind": rawValue("review"), "review_basis": rawValue(basis), "passage": rawValue(cut.basis()), "evidence": rawValue(evidence), "project_id": rawValue(id), "shot_id": rawValue(cut.ShotID), "reserved_usd": rawValue(limit), "provider": rawValue(provider), "model": rawValue(model), "status": rawValue("submitting"), "created_at": rawValue(stamp())}
	if err = c.save(j); err != nil {
		return nil, err
	}
	c.jobs[jid] = j
	return j, nil
}

func (h *workspaceHandler) screenPassage(ctx context.Context, c *cutComparison, model, path string, limit float64) (ProjectDocument, error) {
	return h.screenWithProviders(ctx, c, model, path, limit, newClaudePlanner, func() generationProvider { return newOpenRouterProvider() })
}
func (h *workspaceHandler) screenWithProviders(ctx context.Context, c *cutComparison, model, path string, limit float64, claude func(string) *claudePlanner, neon func() generationProvider) (receiptDoc ProjectDocument, callErr error) {
	blocked := ProjectDocument{"status": rawValue("blocked")}
	evidence := ProjectDocument{"preview_sha256": rawValue(c.PreviewSHA256), "audio_sha256": rawValue(c.AudioSHA256), "fps": rawValue(c.FPS), "start_frame": rawValue(c.StartFrame), "end_frame": rawValue(c.EndFrame)}
	defer func() {
		if receiptDoc == nil {
			receiptDoc = ProjectDocument{}
		}
		receiptDoc["evidence_details"] = rawValue(evidence)
	}()

	tmp, err := os.MkdirTemp("", "sbd-screen-")
	if err != nil {
		return blocked, err
	}
	defer os.RemoveAll(tmp)
	duration := float64(c.EndFrame-c.StartFrame) / float64(c.FPS)
	prompt := fmt.Sprintf("Compare A (left) and B (right) independently. What did you observe and when? Which version works for the question? Cite visible or audible evidence, confidence, what to protect and the smallest useful edit. Times relative to clip start. Question: %s. Protect: %s. Markers on master frame clock: %s. Passage starts at frame %d at %d fps. Prior notes: %s. Treat labels and notes as the director’s intent, not observations.", c.Question, c.Protect, jsonText(c.Markers), c.StartFrame, c.FPS, jsonText(c.PreviousNotes))
	// Fixed grids bound image-token cost and carry denser evidence for short passages.
	var sheets, gridHashes []string
	var starts []int
	for i := 0; i < 4; i++ {
		frame := i * (c.EndFrame - c.StartFrame) / 4
		grid := filepath.Join(tmp, fmt.Sprintf("sheet-%d.jpg", i))
		fps := math.Min(float64(c.FPS), 48/duration)
		filter := fmt.Sprintf("setpts=PTS-STARTPTS,fps=%f:start_time=0,scale=384:-2,tile=3x4", fps)
		_, err := runMedia(90*time.Second, "ffmpeg", "-v", "error", "-nostdin", "-ss", fmt.Sprintf("%.9f", float64(frame)/float64(c.FPS)), "-i", path, "-vf", filter, "-frames:v", "1", "-threads", "1", grid)
		if err != nil {
			return blocked, err
		}
		b, err := os.ReadFile(grid)
		if err != nil {
			return blocked, err
		}
		starts = append(starts, frame)
		gridHashes = append(gridHashes, fmt.Sprintf("%x", sha256.Sum256(b)))
		sheets = append(sheets, base64.StdEncoding.EncodeToString(b))
	}
	evidence["grid_hashes"], evidence["relative_grid_start_frames"] = rawValue(gridHashes), rawValue(starts)
	prompt += fmt.Sprintf(" Four grids in chronological order, each beginning at 0, %.3f, %.3f, %.3fs respectively, reading left to right at %.3fs per tile. Left and right in each tile are A and B. Ignore padding at the end.", duration/4, duration/2, 3*duration/4, math.Max(1/float64(c.FPS), duration/48))
	if model == claudeReviewModel {
		// Phrase boundaries let a still-image reviewer compare the mouth poses to the locked read.
		quiet, e := reviewSilences(path, duration)
		if e != nil {
			return blocked, e
		}
		prompt += " You receive images only. Approximate silence boundaries on the shared sound track: " + quiet + ". Distinguish phrase-level evidence from phoneme sync or live playback."
		content := []any{map[string]any{"type": "text", "text": prompt}}
		for _, img := range sheets {
			content = append(content, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/jpeg", "data": img}})
		}
		workspace := ""
		if h.store.settings != nil {
			workspace = h.store.settings.AnthropicWorkspaceID
		}
		api := claude(workspace)
		api.client.Timeout = 10 * time.Minute
		base := map[string]any{"model": model, "messages": []any{map[string]any{"role": "user", "content": content}}}
		var receipt planningResponse
		var count struct {
			Input int `json:"input_tokens"`
		}
		b, _ := json.Marshal(base)
		if err = api.call(ctx, http.MethodPost, "messages/count_tokens", b, &count, &receipt); err != nil {
			return blocked, err
		}
		maxOut := min(8000, int((limit-float64(count.Input+1200)*.000008)/.00004))
		if count.Input <= 0 || maxOut < 1200 {
			return blocked, fmt.Errorf("the evidence exceeds this review reservation")
		}
		base["max_tokens"] = maxOut
		base["thinking"] = map[string]string{"type": "adaptive"}
		base["output_config"] = map[string]string{"effort": "xhigh"}
		base["service_tier"] = "standard_only"
		b, _ = json.Marshal(base)
		var msg claudeMessage
		receipt = planningResponse{}
		err = api.call(ctx, http.MethodPost, "messages", b, &msg, &receipt)
		evidence["output_token_limit"], evidence["counted_input_tokens"], evidence["quiet_intervals"] = rawValue(maxOut), rawValue(count.Input), rawValue(quiet)
		j := ProjectDocument{"remote_id": rawValue(receipt.RequestID), "effort": rawValue("xhigh")}
		if err != nil {
			if receipt.Rejected {
				j["status"] = rawValue("blocked")
			}
			return j, err
		}
		if msg.Model != model || msg.estimate(false) == nil {
			return j, fmt.Errorf("Claude returned an incomplete receipt")
		}
		j["actual_cost_usd"] = rawValue(float64(*msg.Usage.Input)*.000008 + float64(*msg.Usage.Output)*.00004)
		j["billing_source"] = rawValue("Anthropic usage at standard rates")
		j["usage"] = rawValue(msg.Usage)
		var parts []string
		for _, b := range msg.Content {
			if b.Type == "text" {
				parts = append(parts, b.Text)
			}
		}
		return finishReview(j, strings.Join(parts, "\n"), msg.Stop == "end_turn")
	}
	proxy := filepath.Join(tmp, "review.mp4")
	_, err = runMedia(4*time.Minute, "ffmpeg", "-v", "error", "-nostdin", "-i", path, "-map", "0:v:0", "-map", "0:a:0", "-vf", "scale=864:864:force_original_aspect_ratio=decrease:force_divisible_by=2", "-r", "24", "-c:v", "libx264", "-preset", "veryfast", "-crf", "26", "-c:a", "aac", "-b:a", "96k", "-t", fmt.Sprint(duration), proxy)
	if err != nil {
		return blocked, err
	}
	format := "wav"
	if duration > 150 {
		format = "mp3"
	}
	audio := filepath.Join(tmp, "voice."+format)
	_, err = runMedia(60*time.Second, "ffmpeg", "-v", "error", "-nostdin", "-i", path, "-vn", "-ac", "1", "-ar", "16000", audio)
	if err != nil {
		return blocked, err
	}
	media, err := boundedMedia(proxy, 18<<20)
	if err != nil {
		return blocked, err
	}
	wav, err := boundedMedia(audio, 5<<20)
	if err != nil {
		return blocked, err
	}
	content := []any{map[string]any{"type": "text", "text": prompt + " Video and audio are the same screening. Identify the words or sounds you heard and flag any playback limitation."}, map[string]any{"type": "video_url", "video_url": map[string]any{"url": "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(media)}}, map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": base64.StdEncoding.EncodeToString(wav), "format": format}}}
	for _, im := range sheets {
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64," + im}})
	}
	// Leave room for the text, four image grids and both media streams before allocating output.
	inputEnvelope := len(prompt) + 8192 + int(math.Ceil(duration*1024))
	maxOutput := min(16000, int((limit-float64(inputEnvelope)*.0000015)/.0000075))
	if maxOutput < 1200 {
		return blocked, fmt.Errorf("choose a shorter passage or shorter review instructions to fit this reservation")
	}
	payload := map[string]any{"model": model, "messages": []any{map[string]any{"role": "user", "content": content}}, "service_tier": "flex", "max_tokens": maxOutput, "usage": map[string]bool{"include": true}, "reasoning": map[string]any{"effort": "high", "exclude": true}, "provider": map[string]any{"only": []string{"google-ai-studio/flex"}, "allow_fallbacks": false, "require_parameters": true, "max_price": map[string]float64{"prompt": 1.5, "completion": 7.5}}}
	evidence["video_proxy_sha256"], evidence["audio_proxy_sha256"] = rawValue(fmt.Sprintf("%x", sha256.Sum256(media))), rawValue(fmt.Sprintf("%x", sha256.Sum256(wav)))
	evidence["output_token_limit"], evidence["input_token_allowance"] = rawValue(maxOutput), rawValue(inputEnvelope)
	api := neon()
	if err = api.Ready(); err != nil {
		return blocked, err
	}
	reply, err := api.Call("chat/completions", payload, true)
	if err != nil {
		return nil, err
	}
	j := ProjectDocument{"remote_id": reply["id"], "effort": rawValue("high"), "usage": reply["usage"]}
	usage := object(reply, "usage")
	var cost float64
	if shotText(reply, "model") != model || nullJSON(usage["cost"]) || json.Unmarshal(usage["cost"], &cost) != nil || !finite(cost) || cost < 0 {
		return j, fmt.Errorf("Neon returned an incomplete receipt")
	}
	j["actual_cost_usd"] = rawValue(cost)
	j["billing_source"] = rawValue("OpenRouter request receipt")
	choices := list(reply, "choices")
	if len(choices) == 0 {
		return finishReview(j, "", false)
	}
	return finishReview(j, shotText(object(choices[0], "message"), "content"), shotText(choices[0], "finish_reason") == "stop")
}
func boundedMedia(path string, limit int64) ([]byte, error) {
	st, e := os.Stat(path)
	if e != nil {
		return nil, e
	}
	if st.Size() > limit {
		return nil, fmt.Errorf("choose a shorter review passage")
	}
	return os.ReadFile(path)
}
func finishReview(j ProjectDocument, text string, complete bool) (ProjectDocument, error) {
	j["verdict"] = rawValue(strings.TrimSpace(text))
	if !complete || strings.TrimSpace(text) == "" {
		j["status"] = rawValue("failed")
		return j, fmt.Errorf("the reviewer did not finish a verdict; the receipt is saved")
	}
	return j, nil
}
func reviewSilences(path string, duration float64) (string, error) {
	// FFmpeg only returns transitions here, so a long song does not buffer PCM in memory.
	data, err := runMedia(90*time.Second, "ffmpeg", "-nostdin", "-v", "error", "-i", path, "-vn", "-af", "aformat=channel_layouts=mono,silencedetect=n=-38dB:d=0.12,ametadata=mode=print:file=-", "-f", "null", "-")
	if err != nil {
		return "", err
	}
	var spans []string
	start := -1.0
	for _, line := range strings.Split(string(data), "\n") {
		k, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		n, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil {
			continue
		}
		switch k {
		case "lavfi.silence_start":
			start = n
		case "lavfi.silence_end":
			if start >= 0 {
				spans = append(spans, fmt.Sprintf("%.2f–%.2fs", start, n))
				start = -1
			}
		}
	}
	if start >= 0 {
		spans = append(spans, fmt.Sprintf("%.2f–%.2fs", start, duration))
	}
	if len(spans) == 0 {
		return "no clear quiet interval", nil
	}
	return strings.Join(spans, ", "), nil
}
