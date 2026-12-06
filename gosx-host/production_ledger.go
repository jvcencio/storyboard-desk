package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
)

var externalKinds = []string{"review", "video", "voice", "image"}

func (c *CloudService) recordReceipt(id, sid string, v url.Values) error {
	rid, provider, model := strings.TrimSpace(v.Get("request_id")), strings.TrimSpace(v.Get("provider")), strings.TrimSpace(v.Get("model"))
	cost, e := strconv.ParseFloat(v.Get("cost"), 64)
	if e != nil || !finite(cost) || cost < 0 || rid == "" || len(rid) > 240 || provider == "" || len(provider) > 160 || model == "" || len(model) > 300 || !containsField(externalKinds, v.Get("kind")) {
		return fmt.Errorf("enter the provider, model, request ID and a nonnegative charge")
	}
	outcome := v.Get("outcome")
	if outcome == "" {
		outcome = "Completed"
	}
	if !containsField([]string{"Completed", "Paid reject", "Incomplete review"}, outcome) {
		return fmt.Errorf("choose a valid production outcome")
	}
	if outcome == "Incomplete review" && v.Get("kind") != "review" {
		return fmt.Errorf("incomplete review applies only to review receipts")
	}
	if e := validateText(rawValue(v.Get("verdict"))); e != nil {
		return e
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e = c.load(); e != nil {
		return e
	}
	p, e := c.store.Load(id)
	if e != nil {
		return e
	}
	if _, e = findShot(p, sid); e != nil {
		return e
	}
	for _, j := range c.jobs {
		if shotText(j, "id") == v.Get("existing") {
			continue
		}
		if strings.EqualFold(shotText(j, "provider"), provider) && shotText(j, "remote_id") == rid {
			if shotText(j, "project_id") == id && shotText(j, "kind") == v.Get("kind") && shotText(j, "model") == model && number(j, "actual_cost_usd") == cost && j["actual_cost_usd"] != nil && !nullJSON(j["actual_cost_usd"]) {
				return nil
			}
			return fmt.Errorf("this request is already recorded; reconcile its existing receipt")
		}
	}
	jid := v.Get("existing")
	if jid != "" {
		j := c.jobs[jid]
		if j == nil || shotText(j, "project_id") != id || shotText(j, "kind") != v.Get("kind") || !strings.EqualFold(shotText(j, "provider"), provider) || shotText(j, "model") != model || (shotText(j, "remote_id") != "" && shotText(j, "remote_id") != rid) {
			return fmt.Errorf("receipt does not match the saved request")
		}
		if shotText(j, "status") != "unknown" && shotText(j, "status") != "reconciled" && shotText(j, "status") != "done" && shotText(j, "status") != "failed" {
			return fmt.Errorf("reconcile only a finished or uncertain job")
		}
		if val, ok := j["actual_cost_usd"]; ok && !nullJSON(val) {
			if number(j, "actual_cost_usd") == cost {
				return nil
			}
			return fmt.Errorf("conflicting receipt amount")
		}
		state := shotText(j, "status")
		if state == "unknown" {
			state = "reconciled"
		}
		return c.update(j, ProjectDocument{"actual_cost_usd": rawValue(cost), "billing_source": rawValue("Director verified receipt"), "remote_id": rawValue(rid), "status": rawValue(state), "message": rawValue("Charge reconciled from provider activity"), "ended_at": rawValue(stamp())})
	}
	jid, e = newStorageID()
	if e != nil {
		return e
	}
	j := ProjectDocument{"id": rawValue(jid), "project_id": rawValue(id), "shot_id": rawValue(sid), "kind": rawValue(v.Get("kind")), "provider": rawValue(provider), "model": rawValue(model), "remote_id": rawValue(rid), "actual_cost_usd": rawValue(cost), "reserved_usd": rawValue(0), "billing_source": rawValue("Director verified receipt"), "external": rawValue(true), "status": rawValue("done"), "created_at": rawValue(stamp()), "message": rawValue("External receipt"), "verdict": rawValue(v.Get("verdict"))}
	j["outcome"] = rawValue(outcome)
	j["message"] = rawValue("External receipt · " + outcome)
	if outcome != "Completed" {
		j["status"] = rawValue("failed")
	}
	if basis := v.Get("basis"); basis != "" {
		cut, e := c.store.loadCutComparison(id)
		if e != nil || cut == nil || cut.basis() != basis {
			return fmt.Errorf("comparison changed; reopen it")
		}
		j["passage"] = rawValue(basis)
		if label, _, _ := reviewConfig(model, cut); v.Get("kind") == "review" && label != "" && (strings.TrimSpace(v.Get("verdict")) != "" || outcome == "Incomplete review") {
			j["review_basis"] = rawValue(reviewBasis(cut, model))
		}
	}
	if e = c.save(j); e != nil {
		return e
	}
	c.jobs[jid] = j
	return nil
}
func (w workspacePage) receiptForm(basis string) gosx.Node {
	f := w.form("/production-receipt")
	fields := append(f.controls(), hidden("basis", basis), f.selectField("Purpose", "kind", "review", externalKinds), f.selectField("Outcome", "outcome", "Completed", []string{"Completed", "Paid reject", "Incomplete review"}), f.field("Provider", "provider", "", "text"), f.field("Model", "model", "", "text"), f.field("Provider request ID", "request_id", "", "text"), el("label", txt("Actual charge (USD)"), el("input", attrs("name", "cost", "type", "number", "min", "0", "step", "any", "required", "required"))), f.field("Existing SBD job ID (for reconciliation)", "existing", "", "text"), f.field("Review finding or outcome", "verdict", "", "textarea"), button("Record existing charge"))
	return el("details", el("summary", txt("Record an external receipt or reconcile a job")), el("form", fields...))
}
func (w workspacePage) spendSummary() gosx.Node {
	var actual, units, pending, reviewAmount float64
	for _, j := range list(w.cloudState, "jobs") {
		if shotText(j, "status") == "cancelled" {
			continue
		}
		committed := jobCommitment(j)
		if value, ok := j["actual_cost_usd"]; ok && !nullJSON(value) {
			actual += number(j, "actual_cost_usd")
		} else if value, ok := j["usage_cost_usd"]; ok && !nullJSON(value) {
			u := number(j, "usage_cost_usd")
			units += u
			pending += max(0, committed-u)
		} else {
			pending += committed
		}
		if shotText(j, "kind") == "review" {
			reviewAmount += committed
		}
	}
	uncovered := 0
	for _, s := range w.shots {
		if selectedAsset(s, "clip") == nil {
			uncovered++
		}
	}
	remaining := number(w.cloudState, "allowance_usd") - number(w.cloudState, "committed_usd")
	return cls("section", "paper", el("h3", txt("Production spending")), el("p", txt(fmt.Sprintf("Recorded charges $%.4f · billed units before discounts $%.4f · outstanding reservations $%.4f", actual, units, pending))), el("p", txt(fmt.Sprintf("Reviews $%.4f · remaining allowance $%.4f · %d shots awaiting selected footage", reviewAmount, remaining, uncovered))), w.receiptForm(""))
}
