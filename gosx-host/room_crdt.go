package main

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"m31labs.dev/gosx/crdt"
	crdtsync "m31labs.dev/gosx/crdt/sync"
)

const maxCRDTHistory = 256

var crdtShotStringFields = []string{
	"title",
	"purpose",
	"scene",
	"composition",
	"action",
	"camera",
}

type crdtShotRow struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Purpose     string  `json:"purpose"`
	Scene       string  `json:"scene"`
	Duration    float64 `json:"duration"`
	Composition string  `json:"composition"`
	Action      string  `json:"action"`
	Camera      string  `json:"camera"`
}

type crdtCommitRecord struct {
	Seq           uint64   `json:"seq"`
	Hash          string   `json:"hash"`
	ChangeGroupID string   `json:"change_group_id"`
	Author        string   `json:"author"`
	Revision      int      `json:"revision"`
	Message       string   `json:"message"`
	ChangedShots  []string `json:"changed_shots,omitempty"`
	Timestamp     string   `json:"timestamp"`
}

type roomCRDTSummary struct {
	ProjectID     string                 `json:"project_id"`
	ActorID       string                 `json:"actor_id"`
	Revision      int                    `json:"revision"`
	HeadHash      string                 `json:"head_hash,omitempty"`
	StateVector   map[string]uint64      `json:"state_vector"`
	ShotOrder     []string               `json:"shot_order"`
	Shots         map[string]crdtShotRow `json:"shots"`
	ChangeCount   int                    `json:"change_count"`
	SinceSeq      uint64                 `json:"since_seq,omitempty"`
	History       []crdtCommitRecord     `json:"history"`
	SnapshotB64   string                 `json:"snapshot_b64,omitempty"`
	SnapshotBytes int                    `json:"snapshot_bytes,omitempty"`
}

// roomBoardCRDT mirrors a shared storyboard room's shot order and brief fields
// in a GoSX CRDT document with per-save ChangeGroupID history and incremental
// state-vector summaries for conflict-free multi-peer sync.
type roomBoardCRDT struct {
	mu          sync.Mutex
	doc         *crdt.Doc
	projectID   string
	orderList   crdt.ObjID
	shotsMap    crdt.ObjID
	shotObjs    map[string]crdt.ObjID
	revision    int
	seq         uint64
	headHash    string
	stateVector map[string]uint64
	history     []crdtCommitRecord
}

func newRoomBoardCRDT(project ProjectDocument) (*roomBoardCRDT, error) {
	if project == nil {
		return nil, fmt.Errorf("project document is required for CRDT mirror")
	}
	doc := crdt.NewDoc()
	orderList, err := doc.MakeList(crdt.Root, "shot_order")
	if err != nil {
		return nil, err
	}
	shotsMap, err := doc.MakeMap(crdt.Root, "shots")
	if err != nil {
		return nil, err
	}
	projectID := shotText(project, "id")
	if err := doc.Put(crdt.Root, "project_id", crdt.StringValue(projectID)); err != nil {
		return nil, err
	}
	m := &roomBoardCRDT{
		doc:         doc,
		projectID:   projectID,
		orderList:   orderList,
		shotsMap:    shotsMap,
		shotObjs:    map[string]crdt.ObjID{},
		stateVector: map[string]uint64{},
		history:     []crdtCommitRecord{},
	}
	if _, _, err := m.syncLocked(project, "room-init", "Initial storyboard room mirror", true); err != nil {
		return nil, err
	}
	return m, nil
}

func sanitizeCRDTAuthor(author string) string {
	author = strings.TrimSpace(author)
	if author == "" {
		return "host"
	}
	var b strings.Builder
	for _, r := range author {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() >= 32 {
			break
		}
	}
	if b.Len() == 0 {
		return "host"
	}
	return b.String()
}

// SyncProject diffs the latest saved project document into the CRDT mirror and
// commits a ChangeGroupID entry whenever shot order, brief fields, or revision
// changed.
func (m *roomBoardCRDT) SyncProject(project ProjectDocument, author, message string) (crdtCommitRecord, bool, error) {
	if m == nil || project == nil {
		return crdtCommitRecord{}, false, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.syncLocked(project, author, message, false)
}

func (m *roomBoardCRDT) syncLocked(project ProjectDocument, author, message string, forceCommit bool) (crdtCommitRecord, bool, error) {
	shots := list(project, "shots")
	wantOrder := make([]string, 0, len(shots))
	present := make(map[string]bool, len(shots))
	for _, s := range shots {
		sid := shotText(s, "id")
		if sid == "" {
			continue
		}
		wantOrder = append(wantOrder, sid)
		present[sid] = true
	}

	changed := false
	changedShotSet := map[string]bool{}

	currentOrder := m.readOrderLocked()
	if !slices.Equal(currentOrder, wantOrder) {
		if err := m.replaceOrderLocked(wantOrder); err != nil {
			return crdtCommitRecord{}, false, err
		}
		changed = true
	}

	for _, s := range shots {
		sid := shotText(s, "id")
		if sid == "" {
			continue
		}
		obj, ok := m.shotObjs[sid]
		if !ok {
			if _, existingObj, found := m.doc.Lookup(m.shotsMap, crdt.Prop(sid)); found && existingObj != "" {
				obj = existingObj
			} else {
				created, err := m.doc.MakeMap(m.shotsMap, crdt.Prop(sid))
				if err != nil {
					return crdtCommitRecord{}, false, err
				}
				obj = created
				changed = true
				changedShotSet[sid] = true
			}
			m.shotObjs[sid] = obj
		}

		for _, field := range crdtShotStringFields {
			want := shotText(s, field)
			cur, _, found := m.doc.Lookup(obj, crdt.Prop(field))
			if !found || cur.Kind != crdt.ValueKindString || cur.Str != want {
				if err := m.doc.Put(obj, crdt.Prop(field), crdt.StringValue(want)); err != nil {
					return crdtCommitRecord{}, false, err
				}
				changed = true
				changedShotSet[sid] = true
			}
		}

		wantDur := number(s, "duration")
		curDur, _, found := m.doc.Lookup(obj, "duration")
		if !found || curDur.Kind != crdt.ValueKindFloat || curDur.Float != wantDur {
			if err := m.doc.Put(obj, "duration", crdt.FloatValue(wantDur)); err != nil {
				return crdtCommitRecord{}, false, err
			}
			changed = true
			changedShotSet[sid] = true
		}
	}

	for sid := range m.shotObjs {
		if !present[sid] {
			if err := m.doc.Delete(m.shotsMap, crdt.Prop(sid)); err != nil {
				return crdtCommitRecord{}, false, err
			}
			delete(m.shotObjs, sid)
			changed = true
			changedShotSet[sid] = true
		}
	}

	rev := documentRevision(project)
	if rev != m.revision || forceCommit {
		if err := m.doc.Put(crdt.Root, "revision", crdt.IntValue(int64(rev))); err != nil {
			return crdtCommitRecord{}, false, err
		}
		changed = true
	}

	if !changed && !forceCommit {
		return crdtCommitRecord{}, false, nil
	}

	m.seq++
	cleanAuthor := sanitizeCRDTAuthor(author)
	if strings.TrimSpace(message) == "" {
		message = fmt.Sprintf("Sync revision %d", rev)
	}
	groupID := fmt.Sprintf("%s:rev-%d:%d", cleanAuthor, rev, m.seq)
	hash, err := m.doc.CommitWithGroup(message, groupID)
	if err != nil {
		m.seq--
		return crdtCommitRecord{}, false, err
	}

	changedShots := make([]string, 0, len(changedShotSet))
	for sid := range changedShotSet {
		changedShots = append(changedShots, sid)
	}
	slices.Sort(changedShots)

	m.revision = rev
	m.headHash = hash.String()
	m.stateVector[m.doc.ActorID().String()] = m.seq

	rec := crdtCommitRecord{
		Seq:           m.seq,
		Hash:          m.headHash,
		ChangeGroupID: groupID,
		Author:        cleanAuthor,
		Revision:      rev,
		Message:       message,
		ChangedShots:  changedShots,
		Timestamp:     time.Now().UTC().Format(time.RFC3339),
	}
	m.history = append(m.history, rec)
	if len(m.history) > maxCRDTHistory {
		m.history = append([]crdtCommitRecord(nil), m.history[len(m.history)-maxCRDTHistory:]...)
	}
	return rec, true, nil
}

func (m *roomBoardCRDT) readOrderLocked() []string {
	n, err := m.doc.ListLen(m.orderList)
	if err != nil || n <= 0 {
		return []string{}
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		val, _, ok := m.doc.LookupIndex(m.orderList, i)
		if ok && val.Kind == crdt.ValueKindString && val.Str != "" {
			out = append(out, val.Str)
		}
	}
	return out
}

func (m *roomBoardCRDT) replaceOrderLocked(want []string) error {
	n, err := m.doc.ListLen(m.orderList)
	if err != nil {
		return err
	}
	for i := n - 1; i >= 0; i-- {
		if err := m.doc.DeleteAt(m.orderList, uint64(i)); err != nil {
			return err
		}
	}
	for i, sid := range want {
		if err := m.doc.InsertAt(m.orderList, uint64(i), crdt.StringValue(sid)); err != nil {
			return err
		}
	}
	return nil
}

func (m *roomBoardCRDT) readShotLocked(sid string, obj crdt.ObjID) crdtShotRow {
	row := crdtShotRow{ID: sid}
	readStr := func(prop string) string {
		val, _, ok := m.doc.Lookup(obj, crdt.Prop(prop))
		if ok && val.Kind == crdt.ValueKindString {
			return val.Str
		}
		return ""
	}
	row.Title = readStr("title")
	row.Purpose = readStr("purpose")
	row.Scene = readStr("scene")
	row.Composition = readStr("composition")
	row.Action = readStr("action")
	row.Camera = readStr("camera")
	if val, _, ok := m.doc.Lookup(obj, "duration"); ok && val.Kind == crdt.ValueKindFloat {
		row.Duration = val.Float
	}
	return row
}

// Summary builds a JSON-ready snapshot and incremental state-vector summary.
// Pass since > 0 to return only commit records after that sequence number.
func (m *roomBoardCRDT) Summary(since uint64, includeSnapshot bool) (roomCRDTSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	order := m.readOrderLocked()
	shots := make(map[string]crdtShotRow, len(order))
	for _, sid := range order {
		obj, ok := m.shotObjs[sid]
		if !ok {
			if _, foundObj, found := m.doc.Lookup(m.shotsMap, crdt.Prop(sid)); found && foundObj != "" {
				obj = foundObj
				m.shotObjs[sid] = obj
			}
		}
		if obj != "" {
			shots[sid] = m.readShotLocked(sid, obj)
		}
	}

	sv := make(map[string]uint64, len(m.stateVector))
	for actor, seq := range m.stateVector {
		sv[actor] = seq
	}

	history := make([]crdtCommitRecord, 0, len(m.history))
	for _, rec := range m.history {
		if rec.Seq > since {
			history = append(history, rec)
		}
	}

	summary := roomCRDTSummary{
		ProjectID:   m.projectID,
		ActorID:     m.doc.ActorID().String(),
		Revision:    m.revision,
		HeadHash:    m.headHash,
		StateVector: sv,
		ShotOrder:   order,
		Shots:       shots,
		ChangeCount: int(m.seq),
		SinceSeq:    since,
		History:     history,
	}

	if includeSnapshot {
		raw, err := m.doc.Save()
		if err != nil {
			return roomCRDTSummary{}, err
		}
		summary.SnapshotB64 = base64.StdEncoding.EncodeToString(raw)
		summary.SnapshotBytes = len(raw)
	}
	return summary, nil
}

// SaveBytes serializes the underlying CRDT document for remote peer replication.
func (m *roomBoardCRDT) SaveBytes() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.doc.Save()
}

// Fork creates an independent peer CRDT document with its own distinct ActorID
// initialized with the current room state for conflict-free multi-peer sync.
func (m *roomBoardCRDT) Fork() (*crdt.Doc, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	peer := crdt.NewDoc()
	if err := peer.Merge(m.doc); err != nil {
		return nil, err
	}
	return peer, nil
}

// MergeDoc merges a remote peer CRDT document into the room mirror and updates
// the local shot object index and state vector.
func (m *roomBoardCRDT) MergeDoc(peer *crdt.Doc) error {
	if peer == nil {
		return fmt.Errorf("peer CRDT document is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.doc.Merge(peer); err != nil {
		return err
	}
	m.refreshIndexLocked(peer.ActorID().String())
	return nil
}

// SyncWith exchanges incremental GoSX CRDT sync messages with a peer until converged.
func (m *roomBoardCRDT) SyncWith(peer *crdt.Doc) error {
	if peer == nil {
		return fmt.Errorf("peer CRDT document is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	localState := crdtsync.NewState()
	peerState := crdtsync.NewState()
	for range 16 {
		progressed := false
		if msg, ok := m.doc.GenerateSyncMessage(localState); ok && len(msg) > 0 {
			if err := peer.ReceiveSyncMessage(peerState, msg); err != nil {
				return err
			}
			progressed = true
		}
		if msg, ok := peer.GenerateSyncMessage(peerState); ok && len(msg) > 0 {
			if err := m.doc.ReceiveSyncMessage(localState, msg); err != nil {
				return err
			}
			progressed = true
		}
		if !progressed {
			break
		}
	}
	m.refreshIndexLocked(peer.ActorID().String())
	return nil
}

func (m *roomBoardCRDT) refreshIndexLocked(peerActor string) {
	if _, obj, ok := m.doc.Lookup(crdt.Root, "shot_order"); ok && obj != "" {
		m.orderList = obj
	}
	if _, obj, ok := m.doc.Lookup(crdt.Root, "shots"); ok && obj != "" {
		m.shotsMap = obj
	}
	if val, _, ok := m.doc.Lookup(crdt.Root, "revision"); ok && val.Kind == crdt.ValueKindInt {
		if int(val.Int) > m.revision {
			m.revision = int(val.Int)
		}
	}
	for _, sid := range m.readOrderLocked() {
		if _, obj, ok := m.doc.Lookup(m.shotsMap, crdt.Prop(sid)); ok && obj != "" {
			m.shotObjs[sid] = obj
		}
	}
	if peerActor != "" {
		m.stateVector[peerActor]++
	}
}

func (m *roomBoardCRDT) ChangeCount() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return int(m.seq)
}
