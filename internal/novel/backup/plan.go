package backup

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

type Target string

const (
	TargetProgress      Target = "progress"
	TargetCollect       Target = "collect"
	TargetSeries        Target = "series"
	TargetBookmark      Target = "bookmark"
	TargetMarking       Target = "marking"
	TargetReadRecord    Target = "readRecord"
	TargetTombstone     Target = "tombstone"
	TargetSource        Target = "source"
	TargetSearchKeyword Target = "searchKeyword"
	TargetPref          Target = "pref"
)

type Action string

const (
	ActionInsert Action = "insert"
	ActionUpdate Action = "update"
	ActionDelete Action = "delete"
)

type Op struct {
	Target  Target         `json:"target"`
	Action  Action         `json:"action"`
	Key     string         `json:"key"`
	Payload map[string]any `json:"payload"`
	Label   string         `json:"label,omitempty"`
}

func (o Op) ID() string { return string(o.Target) + ":" + string(o.Action) + ":" + o.Key }

type Conflict struct {
	Target     Target
	Key        string
	Title      string
	Detail     string
	LocalText  string
	RemoteText string
	RemoteOp   Op
	LocalOp    *Op
}

func (c Conflict) ID() string { return string(c.Target) + ":" + c.Key }

type Counts struct {
	Added     int
	Updated   int
	Removed   int
	Conflicts int
	Unchanged int
	Skipped   int
}

func (c Counts) Total() int   { return c.Added + c.Updated + c.Removed }
func (c Counts) IsNoop() bool { return c.Total() == 0 && c.Conflicts == 0 }

type Plan struct {
	Ops       []Op
	Conflicts []Conflict
	Unchanged int
	Skipped   int
}

func (p Plan) Counts() Counts {
	c := Counts{Conflicts: len(p.Conflicts), Unchanged: p.Unchanged, Skipped: p.Skipped}
	for _, op := range p.Ops {
		switch op.Action {
		case ActionInsert:
			c.Added++
		case ActionUpdate:
			c.Updated++
		case ActionDelete:
			c.Removed++
		}
	}
	return c
}

// ResolveConflicts expands conflicts into ops; useRemote is keyed by Conflict.ID().
func (p Plan) ResolveConflicts(useRemote map[string]bool) Plan {
	ops := append([]Op(nil), p.Ops...)
	for _, c := range p.Conflicts {
		if useRemote[c.ID()] {
			ops = append(ops, c.RemoteOp)
		} else if c.LocalOp != nil {
			ops = append(ops, *c.LocalOp)
		}
	}
	return Plan{Ops: ops, Unchanged: p.Unchanged, Skipped: p.Skipped}
}

const TombstoneRetention = 90 * 24 * time.Hour

var (
	SharedPrefKeys = map[string]bool{
		"reader_settings": true, "reader_font_size": true, "reader_book_settings": true,
	}
	DevicePrefKeys = map[string]bool{
		"goal_minutes": true, "shelf_layout": true, "shelf_columns": true,
		"shelf_sort": true, "shelf_view": true, "shelf_order": true, "home_modules": true,
	}
	NeverExportedPrefKeys = map[string]bool{
		"webdav_url": true, "webdav_user": true, "webdav_password": true,
		"webdav_encrypt": true, "webdav_auto_mode": true, "webdav_last_auto_at": true,
		"webdav_last_auto_result": true, "webdav_progress_auto": true,
		"webdav_device_name": true, "device_id": true,
	}
)

func PruneTombstones(in []Tombstone, now time.Time) []Tombstone {
	cutoff := now.Add(-TombstoneRetention)
	var out []Tombstone
	for _, t := range in {
		if t.DeletedAt.After(cutoff) {
			out = append(out, t)
		}
	}
	return out
}

// PlanRestore computes the preview and execution plan from local + remote docs.
// It is a pure function: no IO, no SQL, deterministic ordering.
func PlanRestore(local, remote Document, localDeviceID string, now time.Time) Plan {
	if now.IsZero() {
		now = time.Now()
	}
	var ops []Op
	var conflicts []Conflict
	unchanged, skipped := 0, 0
	insert := func(t Target, key string, payload map[string]any, label string) {
		ops = append(ops, Op{Target: t, Action: ActionInsert, Key: key, Payload: payload, Label: label})
	}
	update := func(t Target, key string, payload map[string]any, label string) {
		ops = append(ops, Op{Target: t, Action: ActionUpdate, Key: key, Payload: payload, Label: label})
	}
	remove := func(t Target, key string, payload map[string]any) {
		ops = append(ops, Op{Target: t, Action: ActionDelete, Key: key, Payload: payload})
	}

	localTombstones := indexTombstones(local.Tombstones)
	remoteTombstones := indexTombstones(remote.Tombstones)
	tombstoned := func(table map[string]Tombstone, kind, key string, stamp time.Time) bool {
		t, ok := table[kind+"|"+key]
		return ok && !stamp.After(t.DeletedAt)
	}

	localCollects := make(map[string]Collect, len(local.Collects))
	for _, c := range local.Collects {
		localCollects[c.Key()] = c
	}
	for _, item := range remote.Collects {
		key := item.Key()
		existing, ok := localCollects[key]
		if !ok {
			// Legacy fallback: sourceKey empty matches by book ID.
			for _, c := range localCollects {
				if c.Book.ID == item.Book.ID {
					existing, ok = c, true
					break
				}
			}
		}
		if !ok {
			insert(TargetCollect, key, collectPayload(item), item.Book.Title)
			continue
		}
		merged, issues, changed := mergeCollectFields(existing, item)
		if len(issues) > 0 {
			var localOp *Op
			if changed {
				localOp = &Op{Target: TargetCollect, Action: ActionUpdate, Key: key,
					Payload: collectPayload(merged), Label: item.Book.Title}
			}
			conflicts = append(conflicts, Conflict{
				Target: TargetCollect, Key: key, Title: item.Book.Title,
				Detail: strings.Join(issues, " / "), LocalText: describeCollect(existing),
				RemoteText: describeCollect(item),
				RemoteOp: Op{Target: TargetCollect, Action: ActionUpdate, Key: key,
					Payload: collectPayload(item), Label: item.Book.Title},
				LocalOp: localOp,
			})
			continue
		}
		if changed {
			update(TargetCollect, key, collectPayload(merged), item.Book.Title)
		} else {
			unchanged++
		}
	}

	localSeries := make(map[string]bool, len(local.Series))
	for _, s := range local.Series {
		localSeries[s.Name] = true
	}
	for _, s := range remote.Series {
		if !localSeries[s.Name] {
			localSeries[s.Name] = true
			insert(TargetSeries, s.Name, seriesPayload(s), s.Name)
		} else {
			unchanged++
		}
	}

	// Progress: history row is authoritative, progress segment is its projection.
	localHistory := make(map[string]History, len(local.Histories))
	for _, h := range local.Histories {
		localHistory[h.Book.ID] = h
	}
	localProgress := make(map[string]Progress, len(local.Progress))
	for _, p := range local.Progress {
		localProgress[p.Key()] = p
	}
	for _, incoming := range collectRemoteProgress(remote) {
		bookID := incoming.BookID
		lh := localHistory[bookID]
		lp := findLocalProgress(localProgress, bookID, incoming.SourceKey)
		localChapter := maxInt(lh.ChapterIndex, lp.ChapterIndex)
		var localStamp *time.Time
		if lh.OpenedAt != nil && (localStamp == nil || lh.OpenedAt.After(*localStamp)) {
			localStamp = lh.OpenedAt
		}
		if lp.UpdatedAt != nil && (localStamp == nil || lp.UpdatedAt.After(*localStamp)) {
			localStamp = lp.UpdatedAt
		}
		knownLocally := lh.Book.ID != "" || lp.BookID != ""
		for _, c := range local.Collects {
			if c.Book.ID == bookID {
				knownLocally = true
				break
			}
		}
		if !knownLocally {
			skipped++
			continue
		}
		remoteChapter := incoming.ChapterIndex
		if remoteChapter > localChapter {
			update(TargetProgress, bookID, progressPayload(incoming, lh.Book,
				maxInt(lh.ReadCount, 1), maxInt(incoming.ChapterCount, lh.ChapterCount), nil),
				progressLabel(lh.Book.Title, bookID, remoteChapter))
			continue
		}
		if remoteChapter == localChapter && remoteChapter > 0 && isAfter(incoming.UpdatedAt, localStamp) {
			loc := incoming.Locator
			if loc == nil {
				loc = lp.Locator
			}
			update(TargetProgress, bookID, progressPayload(incoming, lh.Book,
				maxInt(lh.ReadCount, 1), maxInt(incoming.ChapterCount, lh.ChapterCount), loc),
				progressLabel(lh.Book.Title, bookID, remoteChapter))
			continue
		}
		if localChapter <= 0 && remoteChapter > 0 {
			insert(TargetProgress, bookID, progressPayload(incoming, lh.Book, 1, incoming.ChapterCount, nil),
				progressLabel(lh.Book.Title, bookID, remoteChapter))
			continue
		}
		unchanged++
	}

	localBookmarks := make(map[string]Bookmark, len(local.Bookmarks))
	for _, b := range local.Bookmarks {
		localBookmarks[b.Key()] = b
	}
	for _, item := range remote.Bookmarks {
		key := item.Key()
		if tombstoned(localTombstones, TombstoneBookmark, key, item.CreatedAt) {
			skipped++
			continue
		}
		existing, ok := localBookmarks[key]
		if !ok {
			insert(TargetBookmark, key, structToMap(item), bookmarkLabel(item))
			continue
		}
		if existing.Excerpt != item.Excerpt {
			conflicts = append(conflicts, Conflict{
				Target: TargetBookmark, Key: key, Title: orDefault(existing.BookTitle, existing.BookID),
				Detail: "同位置书签的摘录不同", LocalText: existing.Excerpt, RemoteText: item.Excerpt,
				RemoteOp: Op{Target: TargetBookmark, Action: ActionUpdate, Key: key, Payload: structToMap(item)},
			})
			continue
		}
		unchanged++
	}

	localMarkings := make(map[string]Marking, len(local.Markings))
	for _, m := range local.Markings {
		localMarkings[m.Key()] = m
	}
	for _, item := range remote.Markings {
		key := item.Key()
		if tombstoned(localTombstones, TombstoneMarking, key, item.UpdatedAt) {
			skipped++
			continue
		}
		existing, ok := localMarkings[key]
		if !ok {
			insert(TargetMarking, key, structToMap(item), markingLabel(item))
			continue
		}
		if existing.ContentSignature() != item.ContentSignature() {
			detail := "同一处划线的样式不同"
			if existing.Note != item.Note {
				detail = "同一处划线的笔记不同"
			}
			conflicts = append(conflicts, Conflict{
				Target: TargetMarking, Key: key, Title: orDefault(existing.BookTitle, existing.BookID),
				Detail: detail, LocalText: existing.Note, RemoteText: item.Note,
				RemoteOp: Op{Target: TargetMarking, Action: ActionUpdate, Key: key, Payload: structToMap(item)},
			})
			continue
		}
		unchanged++
	}

	// Remote tombstones suppress older local rows.
	for _, t := range remoteTombstones {
		if _, exists := localTombstones[t.ID()]; exists {
			unchanged++
			continue
		}
		if t.Kind == TombstoneBookmark {
			row, ok := localBookmarks[t.Key]
			if !ok || row.CreatedAt.After(t.DeletedAt) {
				skipped++
				continue
			}
			remove(TargetTombstone, t.ID(), map[string]any{
				"kind": t.Kind, "key": t.Key, "localKey": row.Key(),
			})
		} else {
			row, ok := localMarkings[t.Key]
			if !ok || row.UpdatedAt.After(t.DeletedAt) {
				skipped++
				continue
			}
			remove(TargetTombstone, t.ID(), map[string]any{
				"kind": t.Kind, "key": t.Key, "localKey": row.Key(),
			})
		}
	}
	for _, t := range PruneTombstones(valuesOfTombstones(remoteTombstones), now) {
		if _, exists := localTombstones[t.ID()]; !exists {
			insert(TargetTombstone, t.ID(), structToMap(t), t.Kind)
		}
	}

	// Read records: max by (deviceId, bookId, chapterIndex, day) -> idempotent.
	localRecords := make(map[string]ReadRecord, len(local.ReadRecords))
	for _, r := range local.ReadRecords {
		localRecords[r.Key()] = r
	}
	for _, item := range remote.ReadRecords {
		existing, ok := localRecords[item.Key()]
		if !ok {
			insert(TargetReadRecord, item.Key(), structToMap(item), item.Day)
			continue
		}
		merged := mergeReadRecords(existing, item)
		if merged.Seconds == existing.Seconds && merged.FirstReadAt.Equal(existing.FirstReadAt) &&
			merged.LastReadAt.Equal(existing.LastReadAt) {
			unchanged++
			continue
		}
		update(TargetReadRecord, item.Key(), structToMap(merged), item.Day)
	}

	localSources := make(map[string]string, len(local.Sources))
	for _, s := range local.Sources {
		localSources[s.Key] = sourceSignature(s)
	}
	for _, s := range remote.Sources {
		sig := sourceSignature(s)
		existing, ok := localSources[s.Key]
		if !ok {
			insert(TargetSource, s.Key, structToMap(s), s.Name)
			continue
		}
		if existing != sig {
			conflicts = append(conflicts, Conflict{
				Target: TargetSource, Key: s.Key, Title: s.Name,
				Detail: "同 key 书源内容不同", LocalText: "本地版本", RemoteText: "远端版本",
				RemoteOp: Op{Target: TargetSource, Action: ActionUpdate, Key: s.Key,
					Payload: structToMap(s), Label: s.Name},
			})
			continue
		}
		unchanged++
	}

	localKeywords := make(map[string]bool, len(local.SearchKeywords))
	for _, k := range local.SearchKeywords {
		localKeywords[k] = true
	}
	for _, k := range remote.SearchKeywords {
		if !localKeywords[k] {
			localKeywords[k] = true
			insert(TargetSearchKeyword, k, map[string]any{"keyword": k}, k)
		} else {
			unchanged++
		}
	}

	for k, v := range remote.Prefs {
		if NeverExportedPrefKeys[k] {
			continue
		}
		localValue, exists := local.Prefs[k]
		if exists && localValue == v {
			unchanged++
			continue
		}
		shared, deviceLocal := SharedPrefKeys[k], DevicePrefKeys[k]
		if exists && (deviceLocal || !shared) {
			unchanged++
			continue
		}
		value := v
		if k == "reader_book_settings" {
			value = mergeReaderBookSettings(localValue, v)
		}
		if value == localValue {
			unchanged++
			continue
		}
		update(TargetPref, k, map[string]any{"key": k, "value": value}, k)
	}

	return Plan{Ops: ops, Conflicts: conflicts, Unchanged: unchanged, Skipped: skipped}
}

// MergeDocuments builds the superset pushed on upload (conflicts: local wins).
// Unlike PlanRestore it never skips progress for books unknown locally.
func MergeDocuments(local, remote Document, now time.Time) Document {
	if now.IsZero() {
		now = time.Now()
	}
	out := NewDocument()
	out.ExportedAt = local.ExportedAt
	out.DeviceID = local.DeviceID
	out.DeviceName = local.DeviceName
	out.Kind = local.Kind

	collects := make(map[string]Collect)
	for _, c := range remote.Collects {
		collects[c.Key()] = c
	}
	for _, c := range local.Collects {
		collects[c.Key()] = c
	}
	out.Collects = valuesOfCollects(collects)

	histories := make(map[string]History)
	for _, h := range remote.Histories {
		histories[h.Key()] = h
	}
	for _, h := range local.Histories {
		if other, ok := histories[h.Key()]; ok {
			histories[h.Key()] = History{
				Book:         pickBook(h.Book, other.Book),
				ChapterIndex: maxInt(h.ChapterIndex, other.ChapterIndex),
				ChapterCount: maxInt(h.ChapterCount, other.ChapterCount),
				ReadCount:    maxInt(h.ReadCount, other.ReadCount),
				OpenedAt:     newestTime(h.OpenedAt, other.OpenedAt),
			}
		} else {
			histories[h.Key()] = h
		}
	}
	out.Histories = valuesOfHistories(histories)

	progress := make(map[string]Progress)
	for _, p := range append(append([]Progress(nil), remote.Progress...), local.Progress...) {
		key := p.BookID // matches Flutter upload merge (bookId key)
		existing, ok := progress[key]
		if !ok {
			progress[key] = normalizeCounts(p)
			continue
		}
		takeIncoming := p.ChapterIndex > existing.ChapterIndex ||
			(p.ChapterIndex == existing.ChapterIndex && isAfter(p.UpdatedAt, existing.UpdatedAt))
		chosen := existing
		if takeIncoming {
			chosen = p
			chosen.ChapterCount = maxInt(p.ChapterCount, existing.ChapterCount)
			chosen.ReadCount = maxInt(p.ReadCount, existing.ReadCount)
		} else {
			chosen.ChapterCount = maxInt(p.ChapterCount, existing.ChapterCount)
			chosen.ReadCount = maxInt(p.ReadCount, existing.ReadCount)
			if chosen.Locator == nil {
				chosen.Locator = p.Locator
			}
		}
		progress[key] = chosen
	}
	out.Progress = valuesOfProgress(progress)

	series := make(map[string]Series)
	for _, s := range remote.Series {
		series[s.Name] = s
	}
	for _, s := range local.Series {
		series[s.Name] = s
	}
	out.Series = valuesOfSeries(series)

	bookmarks := make(map[string]Bookmark)
	for _, b := range remote.Bookmarks {
		bookmarks[b.Key()] = b
	}
	for _, b := range local.Bookmarks {
		bookmarks[b.Key()] = b
	}
	markings := make(map[string]Marking)
	for _, m := range remote.Markings {
		markings[m.Key()] = m
	}
	for _, m := range local.Markings {
		markings[m.Key()] = m
	}
	tombstones := make(map[string]Tombstone)
	for _, t := range remote.Tombstones {
		tombstones[t.ID()] = t
	}
	for _, t := range local.Tombstones {
		if other, ok := tombstones[t.ID()]; !ok || t.DeletedAt.After(other.DeletedAt) {
			tombstones[t.ID()] = t
		}
	}
	for _, t := range tombstones {
		if t.Kind == TombstoneBookmark {
			if row, ok := bookmarks[t.Key]; ok && !row.CreatedAt.After(t.DeletedAt) {
				delete(bookmarks, t.Key)
			}
		} else {
			if row, ok := markings[t.Key]; ok && !row.UpdatedAt.After(t.DeletedAt) {
				delete(markings, t.Key)
			}
		}
	}
	out.Bookmarks = valuesOfBookmarks(bookmarks)
	out.Markings = valuesOfMarkings(markings)
	out.Tombstones = PruneTombstones(valuesOfTombstones(tombstones), now)

	records := make(map[string]ReadRecord)
	for _, r := range remote.ReadRecords {
		records[r.Key()] = r
	}
	for _, r := range local.ReadRecords {
		records[r.Key()] = mergeReadRecords(r, records[r.Key()])
	}
	out.ReadRecords = valuesOfRecords(records)

	sources := make(map[string]bool)
	keywords := make(map[string]bool)
	for _, s := range remote.Sources {
		out.Sources = append(out.Sources, s)
		sources[s.Key] = true
	}
	for _, s := range local.Sources {
		if !sources[s.Key] {
			out.Sources = append(out.Sources, s)
		}
	}
	for _, k := range remote.SearchKeywords {
		keywords[k] = true
	}
	for _, k := range local.SearchKeywords {
		keywords[k] = true
	}
	for k := range keywords {
		out.SearchKeywords = append(out.SearchKeywords, k)
	}
	for k, v := range remote.Prefs {
		if !NeverExportedPrefKeys[k] {
			out.Prefs[k] = v
		}
	}
	for k, v := range local.Prefs {
		if !NeverExportedPrefKeys[k] {
			out.Prefs[k] = v
		}
	}
	return out
}

// ProgressURLFor inserts -progress before the file extension.
func ProgressURLFor(backupURL string) string {
	u, err := url.Parse(backupURL)
	if err != nil || u.Path == "" {
		return backupURL
	}
	p := u.Path
	dot, slash := strings.LastIndexByte(p, '.'), strings.LastIndexByte(p, '/')
	at := len(p)
	if dot > slash {
		at = dot
	}
	u.Path = p[:at] + "-progress" + p[at:]
	return u.String()
}

// ---------------------------------------------------------------------------
// internal helpers

func indexTombstones(in []Tombstone) map[string]Tombstone {
	out := make(map[string]Tombstone, len(in))
	for _, t := range in {
		out[t.ID()] = t
	}
	return out
}

func mergeCollectFields(local, remote Collect) (Collect, []string, bool) {
	var issues []string
	changed := false
	group, series, note := local.GroupName, local.SeriesName, local.Note
	mergeField := func(label, l, r string, assign func(string)) {
		l, r = strings.TrimSpace(l), strings.TrimSpace(r)
		if r == "" {
			return
		}
		if l == "" {
			assign(r)
			changed = true
			return
		}
		if l != r {
			issues = append(issues, label+"不同")
		}
	}
	mergeField("分组", local.GroupName, remote.GroupName, func(v string) { group = v })
	mergeField("系列", local.SeriesName, remote.SeriesName, func(v string) { series = v })
	mergeField("备注", local.Note, remote.Note, func(v string) { note = v })
	merged := local
	merged.GroupName, merged.SeriesName, merged.Note = group, series, note
	return merged, issues, changed
}

func describeCollect(c Collect) string {
	var parts []string
	if c.GroupName != "" {
		parts = append(parts, "分组："+c.GroupName)
	}
	if c.SeriesName != "" {
		parts = append(parts, "系列："+c.SeriesName)
	}
	if c.Note != "" {
		parts = append(parts, "备注："+ellipsis(c.Note))
	}
	if len(parts) == 0 {
		return "（无分组/系列/备注）"
	}
	return strings.Join(parts, " · ")
}

func collectRemoteProgress(doc Document) map[string]Progress {
	result := make(map[string]Progress)
	put := func(p Progress) {
		existing, ok := result[p.BookID]
		if !ok || p.ChapterIndex > existing.ChapterIndex ||
			(p.ChapterIndex == existing.ChapterIndex && isAfter(p.UpdatedAt, existing.UpdatedAt)) {
			result[p.BookID] = p
		} else if p.Locator != nil && existing.Locator == nil {
			existing.Locator = p.Locator
			result[p.BookID] = existing
		}
	}
	for _, p := range doc.Progress {
		put(p)
	}
	for _, h := range doc.Histories {
		put(Progress{
			BookID: h.Book.ID, SourceKey: h.Book.SourceKey, ChapterIndex: h.ChapterIndex,
			ChapterCount: h.ChapterCount, ReadCount: maxInt(h.ReadCount, 1), UpdatedAt: h.OpenedAt,
		})
	}
	for _, c := range doc.Collects {
		if c.ChapterIndex <= 0 {
			continue
		}
		put(Progress{
			BookID: c.Book.ID, SourceKey: c.Book.SourceKey, ChapterIndex: c.ChapterIndex,
			ChapterCount: c.ChapterCount, ReadCount: 1, UpdatedAt: c.UpdatedAt,
		})
	}
	return result
}

func findLocalProgress(index map[string]Progress, bookID, sourceKey string) Progress {
	if p, ok := index[BookKey(bookID, sourceKey)]; ok {
		return p
	}
	if sourceKey != "" {
		if p, ok := index[bookID]; ok && p.SourceKey == "" {
			return p
		}
	}
	for _, p := range index {
		if p.BookID == bookID {
			return p
		}
	}
	return Progress{}
}

func progressPayload(p Progress, book models.Summary, readCount, chapterCount int, keepLocator *models.Locator) map[string]any {
	m := map[string]any{
		"bookId": p.BookID, "chapterIndex": p.ChapterIndex,
		"chapterCount": chapterCount, "readCount": maxInt(readCount, p.ReadCount),
	}
	if book.ID != "" {
		m["book"] = book
	}
	loc := keepLocator
	if loc == nil {
		loc = p.Locator
	}
	if loc != nil {
		m["locator"] = loc
	}
	if p.SourceKey != "" {
		m["sourceKey"] = p.SourceKey
	}
	if p.UpdatedAt != nil {
		m["updatedAt"] = p.UpdatedAt.Format(time.RFC3339)
	}
	return m
}

func normalizeCounts(p Progress) Progress {
	p.ReadCount = maxInt(p.ReadCount, 1)
	return p
}

func mergeReadRecords(a, b ReadRecord) ReadRecord {
	out := a
	out.Seconds = maxInt(a.Seconds, b.Seconds)
	if a.BookTitle == "" {
		out.BookTitle = b.BookTitle
	}
	if a.ChapterName == "" {
		out.ChapterName = b.ChapterName
	}
	if a.FirstReadAt.IsZero() || (!b.FirstReadAt.IsZero() && b.FirstReadAt.Before(a.FirstReadAt)) {
		out.FirstReadAt = b.FirstReadAt
	}
	if b.LastReadAt.After(a.LastReadAt) {
		out.LastReadAt = b.LastReadAt
	}
	return out
}

func mergeReaderBookSettings(localRaw, remoteRaw string) string {
	lm, rm := decodeStringMap(localRaw), decodeStringMap(remoteRaw)
	if len(rm) == 0 {
		return localRaw
	}
	if len(lm) == 0 {
		return remoteRaw
	}
	merged := make(map[string]any, len(lm)+len(rm))
	for k, v := range rm {
		merged[k] = v
	}
	for k, v := range lm {
		merged[k] = v
	}
	b, _ := json.Marshal(merged)
	return string(b)
}

func decodeStringMap(raw string) map[string]any {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	return m
}

func sourceSignature(s source.BookSource) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func structToMap(v any) map[string]any {
	b, err := json.Marshal(v)
	if err != nil {
		return map[string]any{}
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func collectPayload(c Collect) map[string]any { return structToMap(c) }
func seriesPayload(s Series) map[string]any   { return structToMap(s) }

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func ellipsis(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	runes := []rune(s)
	if len(runes) <= 24 {
		return s
	}
	return string(runes[:24]) + "…"
}

func pickBook(a, b models.Summary) models.Summary {
	if a.Title != "" {
		return a
	}
	return b
}

func valuesOfCollects(m map[string]Collect) []Collect {
	var out []Collect
	for _, c := range m {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key() < out[j].Key() })
	return out
}
func valuesOfHistories(m map[string]History) []History {
	var out []History
	for _, h := range m {
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key() < out[j].Key() })
	return out
}
func valuesOfProgress(m map[string]Progress) []Progress {
	var out []Progress
	for _, p := range m {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key() < out[j].Key() })
	return out
}
func valuesOfSeries(m map[string]Series) []Series {
	var out []Series
	for _, s := range m {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
func valuesOfBookmarks(m map[string]Bookmark) []Bookmark {
	var out []Bookmark
	for _, b := range m {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return bKey(out[i]) < bKey(out[j]) })
	return out
}
func bKey(b Bookmark) string { return b.Key() }
func valuesOfMarkings(m map[string]Marking) []Marking {
	var out []Marking
	for _, x := range m {
		out = append(out, x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key() < out[j].Key() })
	return out
}
func valuesOfRecords(m map[string]ReadRecord) []ReadRecord {
	var out []ReadRecord
	for _, r := range m {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key() < out[j].Key() })
	return out
}
func valuesOfTombstones(m map[string]Tombstone) []Tombstone {
	var out []Tombstone
	for _, t := range m {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

func newestTime(a, b *time.Time) *time.Time {
	if isAfter(a, b) {
		return a
	}
	return b
}

func progressLabel(title, bookID string, chapter int) string {
	if title == "" {
		title = bookID
	}
	return fmt.Sprintf("%s · 第 %d 章", title, chapter)
}

func bookmarkLabel(b Bookmark) string {
	if b.ChapterName != "" {
		return b.ChapterName
	}
	return b.BookTitle
}

func markingLabel(m Marking) string {
	if m.ChapterName != "" {
		return m.ChapterName
	}
	return m.BookTitle
}
