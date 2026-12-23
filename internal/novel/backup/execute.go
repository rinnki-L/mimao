package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/rinnki-L/mimao/internal/novel/data"
	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

// JournalEntry is one reversible write. Before/After are typed row snapshots
// (nil means "row did not exist" / "row deleted"). They are JSON-serializable so
// a journal can be persisted and replayed later.
type JournalEntry struct {
	Target Target `json:"target"`
	Action Action `json:"action"`
	Key    string `json:"key"`
	Label  string `json:"label,omitempty"`
	Before any    `json:"before,omitempty"`
	After  any    `json:"after,omitempty"`
}

// Journal is the ordered record of an Apply, enough to Undo it.
type Journal struct {
	Entries   []JournalEntry `json:"entries"`
	AppliedAt time.Time      `json:"appliedAt"`
}

// Apply writes every op in plan into store, capturing a before/after snapshot
// per row. It writes plan.Ops as-is; callers resolve conflicts first (see
// Plan.ResolveConflicts). On a mid-apply failure it rolls back everything
// applied so far and returns the error.
func Apply(ctx context.Context, store *data.Store, plan Plan) (*Journal, error) {
	if store == nil {
		return nil, errors.New("backup: 数据库尚未初始化")
	}
	journal := &Journal{AppliedAt: time.Now()}
	for _, op := range plan.Ops {
		entry, err := applyOp(ctx, store, op)
		if err != nil {
			_, _, _ = undoJournal(ctx, store, journal)
			return nil, fmt.Errorf("应用备份条目失败（%s）：%w", op.ID(), err)
		}
		journal.Entries = append(journal.Entries, entry)
	}
	return journal, nil
}

// Undo rolls back a journal in reverse order. A row is only restored when its
// current value still equals the value this Apply wrote; rows changed by anyone
// else in the meantime are left untouched and counted as skipped.
func Undo(ctx context.Context, store *data.Store, journal *Journal) error {
	_, _, err := undoJournal(ctx, store, journal)
	return err
}

// UndoCounts reports how many rows an Undo restored vs. skipped.
func UndoCounts(ctx context.Context, store *data.Store, journal *Journal) (restored, skipped int, err error) {
	return undoJournal(ctx, store, journal)
}

func undoJournal(ctx context.Context, store *data.Store, journal *Journal) (restored, skipped int, err error) {
	if store == nil {
		return 0, 0, errors.New("backup: 数据库尚未初始化")
	}
	if journal == nil {
		return 0, 0, nil
	}
	for i := len(journal.Entries) - 1; i >= 0; i-- {
		e := journal.Entries[i]
		ident := e.Before
		if ident == nil {
			ident = e.After
		}
		if ident == nil {
			continue
		}
		current, readErr := readCurrent(ctx, store, e.Target, ident)
		if readErr != nil {
			return restored, skipped, readErr
		}
		if !snapEqual(current, e.After) {
			skipped++
			continue
		}
		if e.Before == nil {
			if err := deleteState(ctx, store, e.Target, ident); err != nil {
				return restored, skipped, err
			}
		} else if err := restoreState(ctx, store, e.Target, e.Before); err != nil {
			return restored, skipped, err
		}
		restored++
	}
	return restored, skipped, nil
}

// ---------------------------------------------------------------------------
// Per-op apply

func applyOp(ctx context.Context, store *data.Store, op Op) (JournalEntry, error) {
	switch op.Target {
	case TargetProgress:
		return applyProgress(ctx, store, op)
	case TargetCollect:
		return applyCollect(ctx, store, op)
	case TargetSeries:
		return applySeries(ctx, store, op)
	case TargetBookmark:
		return applyBookmark(ctx, store, op)
	case TargetMarking:
		return applyMarking(ctx, store, op)
	case TargetReadRecord:
		return applyReadRecord(ctx, store, op)
	case TargetTombstone:
		return applyTombstone(ctx, store, op)
	case TargetSource:
		return applySource(ctx, store, op)
	case TargetSearchKeyword:
		return applyKeyword(ctx, store, op)
	case TargetPref:
		return applyPref(ctx, store, op)
	}
	return JournalEntry{}, fmt.Errorf("未知的备份目标：%s", op.Target)
}

func applyProgress(ctx context.Context, store *data.Store, op Op) (JournalEntry, error) {
	var p struct {
		BookID       string          `json:"bookId"`
		SourceKey    string          `json:"sourceKey"`
		ChapterIndex int             `json:"chapterIndex"`
		ChapterCount int             `json:"chapterCount"`
		ReadCount    int             `json:"readCount"`
		Book         models.Summary  `json:"book"`
		Locator      *models.Locator `json:"locator"`
		UpdatedAt    string          `json:"updatedAt"`
	}
	if err := decodeInto(op.Payload, &p); err != nil {
		return JournalEntry{}, err
	}
	ref := models.Ref{ID: p.BookID, SourceKey: p.SourceKey}
	before, err := store.History(ctx, ref)
	if err != nil {
		return JournalEntry{}, err
	}
	if op.Action == ActionDelete {
		err = store.DeleteHistory(ctx, ref)
	} else {
		title := firstNonEmpty(p.Book.Title, histTitle(before), p.BookID)
		cover := firstNonEmpty(p.Book.CoverURL, histCover(before))
		err = store.RestoreProgress(ctx, ref, title, cover, p.ChapterIndex, p.ChapterCount,
			nonZero(p.ReadCount, 1), p.Locator, parsePayloadTime(p.UpdatedAt))
	}
	if err != nil {
		return JournalEntry{}, err
	}
	after, err := store.History(ctx, ref)
	if err != nil {
		return JournalEntry{}, err
	}
	return JournalEntry{Target: op.Target, Action: op.Action, Key: op.Key, Label: op.Label,
		Before: snapshotHistory(before), After: snapshotHistory(after)}, nil
}

func applyCollect(ctx context.Context, store *data.Store, op Op) (JournalEntry, error) {
	var c Collect
	if err := decodeInto(op.Payload, &c); err != nil {
		return JournalEntry{}, err
	}
	ref := c.Book.Ref()
	before, err := store.ShelfRowFor(ctx, ref)
	if err != nil {
		return JournalEntry{}, err
	}
	if op.Action == ActionDelete {
		if err := store.DeleteShelf(ctx, ref); err != nil {
			return JournalEntry{}, err
		}
		after, err := store.ShelfRowFor(ctx, ref)
		if err != nil {
			return JournalEntry{}, err
		}
		return JournalEntry{Target: op.Target, Action: op.Action, Key: op.Key, Label: op.Label,
			Before: snapshotShelf(before), After: snapshotShelf(after)}, nil
	}
	book := c.Book
	if before != nil {
		book = mergeBookFallback(book, before.Book)
	}
	collectedAt := time.Now()
	switch {
	case c.UpdatedAt != nil:
		collectedAt = *c.UpdatedAt
	case before != nil:
		collectedAt = before.CollectedAt
	}
	row := data.ShelfRow{
		Book: book, GroupName: c.GroupName, Note: c.Note, SeriesName: c.SeriesName,
		Starred: true, CollectedAt: collectedAt,
	}
	if before != nil {
		row.CustomCoverPath = before.CustomCoverPath
	}
	if err := store.RestoreShelf(ctx, row); err != nil {
		return JournalEntry{}, err
	}
	after, err := store.ShelfRowFor(ctx, c.Book.Ref())
	if err != nil {
		return JournalEntry{}, err
	}
	return JournalEntry{Target: op.Target, Action: op.Action, Key: op.Key, Label: op.Label,
		Before: snapshotShelf(before), After: snapshotShelf(after)}, nil
}

func applySeries(ctx context.Context, store *data.Store, op Op) (JournalEntry, error) {
	name := op.Key
	if v, ok := op.Payload["name"]; ok && strings.TrimSpace(fmt.Sprint(v)) != "" {
		name = fmt.Sprint(v)
	}
	beforeAt, beforeOK, err := store.SeriesCreatedAt(ctx, name)
	if err != nil {
		return JournalEntry{}, err
	}
	if op.Action == ActionDelete {
		err = store.DeleteSeries(ctx, name)
	} else {
		createdAt := parsePayloadTime(mapString(op.Payload, "createdAt"))
		if createdAt.IsZero() && beforeOK {
			createdAt = beforeAt
		}
		err = store.RestoreSeries(ctx, name, createdAt)
	}
	if err != nil {
		return JournalEntry{}, err
	}
	afterAt, afterOK, err := store.SeriesCreatedAt(ctx, name)
	if err != nil {
		return JournalEntry{}, err
	}
	return JournalEntry{Target: op.Target, Action: op.Action, Key: op.Key, Label: op.Label,
		Before: seriesSnapshot(beforeOK, name, beforeAt),
		After:  seriesSnapshot(afterOK, name, afterAt)}, nil
}

func applyBookmark(ctx context.Context, store *data.Store, op Op) (JournalEntry, error) {
	var b Bookmark
	if err := decodeInto(op.Payload, &b); err != nil {
		return JournalEntry{}, err
	}
	key := data.Bookmark{BookID: b.BookID, SourceKey: b.SourceKey, ChapterIndex: b.ChapterIndex,
		Paragraph: b.Paragraph, CharOffset: b.CharOffset}
	before, err := store.FindBookmark(ctx, key)
	if err != nil {
		return JournalEntry{}, err
	}
	if op.Action == ActionDelete {
		err = store.DeleteBookmark(ctx, key)
	} else {
		err = store.UpsertBookmark(ctx, data.Bookmark{
			BookID: b.BookID, SourceKey: b.SourceKey, ChapterIndex: b.ChapterIndex,
			Paragraph: b.Paragraph, CharOffset: b.CharOffset, BookTitle: b.BookTitle,
			BookAuthor: b.BookAuthor, BookURL: b.BookURL, ChapterName: b.ChapterName,
			Excerpt: b.Excerpt, Unresolved: b.Unresolved, CreatedAt: b.CreatedAt,
		})
	}
	if err != nil {
		return JournalEntry{}, err
	}
	after, err := store.FindBookmark(ctx, key)
	if err != nil {
		return JournalEntry{}, err
	}
	return JournalEntry{Target: op.Target, Action: op.Action, Key: op.Key, Label: op.Label,
		Before: snapshotBookmark(before), After: snapshotBookmark(after)}, nil
}

func applyMarking(ctx context.Context, store *data.Store, op Op) (JournalEntry, error) {
	var m Marking
	if err := decodeInto(op.Payload, &m); err != nil {
		return JournalEntry{}, err
	}
	key := data.Highlight{BookID: m.BookID, SourceKey: m.SourceKey, ChapterIndex: m.ChapterIndex,
		Paragraph: m.Paragraph, StartOffset: m.StartOffset, EndOffset: m.EndOffset}
	before, err := store.FindHighlight(ctx, key)
	if err != nil {
		return JournalEntry{}, err
	}
	if op.Action == ActionDelete {
		err = store.DeleteHighlight(ctx, key)
	} else {
		err = store.UpsertHighlight(ctx, data.Highlight{
			BookID: m.BookID, SourceKey: m.SourceKey, ChapterIndex: m.ChapterIndex,
			Paragraph: m.Paragraph, StartOffset: m.StartOffset, EndOffset: m.EndOffset,
			BookTitle: m.BookTitle, BookAuthor: m.BookAuthor, BookURL: m.BookURL,
			ChapterName: m.ChapterName, StyleJSON: m.StyleJSON, Note: m.Note,
			Unresolved: m.Unresolved, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
		})
	}
	if err != nil {
		return JournalEntry{}, err
	}
	after, err := store.FindHighlight(ctx, key)
	if err != nil {
		return JournalEntry{}, err
	}
	return JournalEntry{Target: op.Target, Action: op.Action, Key: op.Key, Label: op.Label,
		Before: snapshotMarking(before), After: snapshotMarking(after)}, nil
}

func applyReadRecord(ctx context.Context, store *data.Store, op Op) (JournalEntry, error) {
	var r ReadRecord
	if err := decodeInto(op.Payload, &r); err != nil {
		return JournalEntry{}, err
	}
	key := data.ReadRecord{DeviceID: r.DeviceID, BookID: r.BookID, ChapterIndex: r.ChapterIndex, Day: r.Day}
	before, err := store.FindReadRecord(ctx, key)
	if err != nil {
		return JournalEntry{}, err
	}
	if op.Action == ActionDelete {
		err = store.DeleteReadRecord(ctx, key)
	} else {
		err = store.UpsertReadRecord(ctx, data.ReadRecord{
			DeviceID: r.DeviceID, BookID: r.BookID, BookTitle: r.BookTitle,
			ChapterIndex: r.ChapterIndex, ChapterName: r.ChapterName, Day: r.Day,
			Seconds: r.Seconds, FirstReadAt: r.FirstReadAt, LastReadAt: r.LastReadAt,
		})
	}
	if err != nil {
		return JournalEntry{}, err
	}
	after, err := store.FindReadRecord(ctx, key)
	if err != nil {
		return JournalEntry{}, err
	}
	return JournalEntry{Target: op.Target, Action: op.Action, Key: op.Key, Label: op.Label,
		Before: snapshotRecord(before), After: snapshotRecord(after)}, nil
}

func applyTombstone(ctx context.Context, store *data.Store, op Op) (JournalEntry, error) {
	if op.Action == ActionDelete {
		return applyTombstoneSuppress(ctx, store, op)
	}
	var t Tombstone
	if err := decodeInto(op.Payload, &t); err != nil {
		return JournalEntry{}, err
	}
	before, err := store.FindTombstone(ctx, t.Kind, t.Key)
	if err != nil {
		return JournalEntry{}, err
	}
	if err := store.UpsertTombstone(ctx, data.Tombstone{
		Kind: t.Kind, Key: t.Key, DeviceID: t.DeviceID, DeletedAt: t.DeletedAt,
	}); err != nil {
		return JournalEntry{}, err
	}
	after, err := store.FindTombstone(ctx, t.Kind, t.Key)
	if err != nil {
		return JournalEntry{}, err
	}
	return JournalEntry{Target: op.Target, Action: op.Action, Key: op.Key, Label: op.Label,
		Before: snapshotTombstone(before), After: snapshotTombstone(after)}, nil
}

// applyTombstoneSuppress deletes the local bookmark/marking row a remote
// tombstone supersedes. It is journaled under the bookmark/marking target so a
// later Undo restores the exact original row.
func applyTombstoneSuppress(ctx context.Context, store *data.Store, op Op) (JournalEntry, error) {
	kind := mapString(op.Payload, "kind")
	localKey := mapString(op.Payload, "localKey")
	parts := strings.Split(localKey, "|")
	if kind == TombstoneBookmark {
		if len(parts) < 5 {
			return JournalEntry{}, fmt.Errorf("书签键无效：%q", localKey)
		}
		key := data.Bookmark{BookID: parts[0], SourceKey: parts[1], ChapterIndex: atoiSafe(parts[2]),
			Paragraph: atoiSafe(parts[3]), CharOffset: atoiSafe(parts[4])}
		before, err := store.FindBookmark(ctx, key)
		if err != nil {
			return JournalEntry{}, err
		}
		if err := store.DeleteBookmark(ctx, key); err != nil {
			return JournalEntry{}, err
		}
		after, err := store.FindBookmark(ctx, key)
		if err != nil {
			return JournalEntry{}, err
		}
		return JournalEntry{Target: TargetBookmark, Action: ActionDelete, Key: localKey, Label: op.Label,
			Before: snapshotBookmark(before), After: snapshotBookmark(after)}, nil
	}
	if len(parts) < 6 {
		return JournalEntry{}, fmt.Errorf("划线键无效：%q", localKey)
	}
	key := data.Highlight{BookID: parts[0], SourceKey: parts[1], ChapterIndex: atoiSafe(parts[2]),
		Paragraph: atoiSafe(parts[3]), StartOffset: atoiSafe(parts[4]), EndOffset: atoiSafe(parts[5])}
	before, err := store.FindHighlight(ctx, key)
	if err != nil {
		return JournalEntry{}, err
	}
	if err := store.DeleteHighlight(ctx, key); err != nil {
		return JournalEntry{}, err
	}
	after, err := store.FindHighlight(ctx, key)
	if err != nil {
		return JournalEntry{}, err
	}
	return JournalEntry{Target: TargetMarking, Action: ActionDelete, Key: localKey, Label: op.Label,
		Before: snapshotMarking(before), After: snapshotMarking(after)}, nil
}

func applySource(ctx context.Context, store *data.Store, op Op) (JournalEntry, error) {
	var s source.BookSource
	if err := decodeInto(op.Payload, &s); err != nil {
		return JournalEntry{}, err
	}
	before, err := store.Source(ctx, s.Key)
	if err != nil {
		return JournalEntry{}, err
	}
	if op.Action == ActionDelete {
		err = store.DeleteSource(ctx, s.Key)
	} else {
		err = store.UpsertSource(ctx, s)
	}
	if err != nil {
		return JournalEntry{}, err
	}
	after, err := store.Source(ctx, s.Key)
	if err != nil {
		return JournalEntry{}, err
	}
	return JournalEntry{Target: op.Target, Action: op.Action, Key: op.Key, Label: op.Label,
		Before: snapshotSource(before), After: snapshotSource(after)}, nil
}

func applyKeyword(ctx context.Context, store *data.Store, op Op) (JournalEntry, error) {
	keyword := op.Key
	if v, ok := op.Payload["keyword"]; ok && strings.TrimSpace(fmt.Sprint(v)) != "" {
		keyword = fmt.Sprint(v)
	}
	beforeOK, err := store.HasSearchKeyword(ctx, keyword)
	if err != nil {
		return JournalEntry{}, err
	}
	if op.Action == ActionDelete {
		err = store.DeleteSearchKeyword(ctx, keyword)
	} else {
		err = store.AddSearchKeyword(ctx, keyword)
	}
	if err != nil {
		return JournalEntry{}, err
	}
	afterOK, err := store.HasSearchKeyword(ctx, keyword)
	if err != nil {
		return JournalEntry{}, err
	}
	return JournalEntry{Target: op.Target, Action: op.Action, Key: op.Key, Label: op.Label,
		Before: keywordSnapshot(beforeOK, keyword), After: keywordSnapshot(afterOK, keyword)}, nil
}

func applyPref(ctx context.Context, store *data.Store, op Op) (JournalEntry, error) {
	key := mapString(op.Payload, "key")
	value := mapString(op.Payload, "value")
	beforeVal, beforeOK, err := store.GetSetting(key)
	if err != nil {
		return JournalEntry{}, err
	}
	if op.Action == ActionDelete {
		err = store.DeleteSetting(ctx, key)
	} else {
		err = store.SetSetting(key, value)
	}
	if err != nil {
		return JournalEntry{}, err
	}
	afterVal, afterOK, err := store.GetSetting(key)
	if err != nil {
		return JournalEntry{}, err
	}
	return JournalEntry{Target: op.Target, Action: op.Action, Key: op.Key, Label: op.Label,
		Before: prefSnapshot(beforeOK, key, beforeVal), After: prefSnapshot(afterOK, key, afterVal)}, nil
}

// ---------------------------------------------------------------------------
// Read / restore / delete current state

func readCurrent(ctx context.Context, store *data.Store, target Target, sample any) (any, error) {
	switch target {
	case TargetProgress:
		s := sample.(*historySnap)
		row, err := store.History(ctx, models.Ref{ID: s.BookID, SourceKey: s.SourceKey})
		if err != nil {
			return nil, err
		}
		return snapshotHistory(row), nil
	case TargetCollect:
		s := sample.(*shelfSnap)
		row, err := store.ShelfRowFor(ctx, s.Book.Ref())
		if err != nil {
			return nil, err
		}
		return snapshotShelf(row), nil
	case TargetSeries:
		s := sample.(*seriesSnap)
		t, ok, err := store.SeriesCreatedAt(ctx, s.Name)
		if err != nil {
			return nil, err
		}
		return seriesSnapshot(ok, s.Name, t), nil
	case TargetBookmark:
		s := sample.(*bookmarkSnap)
		row, err := store.FindBookmark(ctx, data.Bookmark{BookID: s.BookID, SourceKey: s.SourceKey,
			ChapterIndex: s.ChapterIndex, Paragraph: s.Paragraph, CharOffset: s.CharOffset})
		if err != nil {
			return nil, err
		}
		return snapshotBookmark(row), nil
	case TargetMarking:
		s := sample.(*markingSnap)
		row, err := store.FindHighlight(ctx, data.Highlight{BookID: s.BookID, SourceKey: s.SourceKey,
			ChapterIndex: s.ChapterIndex, Paragraph: s.Paragraph, StartOffset: s.StartOffset, EndOffset: s.EndOffset})
		if err != nil {
			return nil, err
		}
		return snapshotMarking(row), nil
	case TargetReadRecord:
		s := sample.(*recordSnap)
		row, err := store.FindReadRecord(ctx, data.ReadRecord{DeviceID: s.DeviceID, BookID: s.BookID,
			ChapterIndex: s.ChapterIndex, Day: s.Day})
		if err != nil {
			return nil, err
		}
		return snapshotRecord(row), nil
	case TargetTombstone:
		s := sample.(*tombstoneSnap)
		row, err := store.FindTombstone(ctx, s.Kind, s.Key)
		if err != nil {
			return nil, err
		}
		return snapshotTombstone(row), nil
	case TargetSource:
		s := sample.(*sourceSnap)
		src, err := store.Source(ctx, s.Key)
		if err != nil {
			return nil, err
		}
		return snapshotSource(src), nil
	case TargetSearchKeyword:
		s := sample.(*keywordSnap)
		ok, err := store.HasSearchKeyword(ctx, s.Keyword)
		if err != nil {
			return nil, err
		}
		return keywordSnapshot(ok, s.Keyword), nil
	case TargetPref:
		s := sample.(*prefSnap)
		val, ok, err := store.GetSetting(s.Key)
		if err != nil {
			return nil, err
		}
		return prefSnapshot(ok, s.Key, val), nil
	}
	return nil, fmt.Errorf("未知的备份目标：%s", target)
}

func restoreState(ctx context.Context, store *data.Store, target Target, snap any) error {
	switch target {
	case TargetProgress:
		s := snap.(*historySnap)
		return store.RestoreProgress(ctx, models.Ref{ID: s.BookID, SourceKey: s.SourceKey},
			s.Title, s.CoverURL, s.ChapterIndex, s.ChapterCount, s.ReadCount, s.Locator, msToTime(s.OpenedAtMS))
	case TargetCollect:
		s := snap.(*shelfSnap)
		return store.RestoreShelf(ctx, data.ShelfRow{Book: s.Book, GroupName: s.GroupName, Note: s.Note,
			SeriesName: s.SeriesName, CustomCoverPath: s.CustomCoverPath, Starred: s.Starred,
			CollectedAt: msToTime(s.CollectedAtMS)})
	case TargetSeries:
		s := snap.(*seriesSnap)
		return store.RestoreSeries(ctx, s.Name, msToTime(s.CreatedAtMS))
	case TargetBookmark:
		s := snap.(*bookmarkSnap)
		return store.UpsertBookmark(ctx, data.Bookmark{BookID: s.BookID, SourceKey: s.SourceKey,
			ChapterIndex: s.ChapterIndex, Paragraph: s.Paragraph, CharOffset: s.CharOffset,
			BookTitle: s.BookTitle, BookAuthor: s.BookAuthor, BookURL: s.BookURL,
			ChapterName: s.ChapterName, Excerpt: s.Excerpt, Unresolved: s.Unresolved,
			CreatedAt: msToTime(s.CreatedAtMS)})
	case TargetMarking:
		s := snap.(*markingSnap)
		return store.UpsertHighlight(ctx, data.Highlight{BookID: s.BookID, SourceKey: s.SourceKey,
			ChapterIndex: s.ChapterIndex, Paragraph: s.Paragraph, StartOffset: s.StartOffset,
			EndOffset: s.EndOffset, BookTitle: s.BookTitle, BookAuthor: s.BookAuthor,
			BookURL: s.BookURL, ChapterName: s.ChapterName, StyleJSON: s.StyleJSON, Note: s.Note,
			Unresolved: s.Unresolved, CreatedAt: msToTime(s.CreatedAtMS), UpdatedAt: msToTime(s.UpdatedAtMS)})
	case TargetReadRecord:
		s := snap.(*recordSnap)
		return store.UpsertReadRecord(ctx, data.ReadRecord{DeviceID: s.DeviceID, BookID: s.BookID,
			BookTitle: s.BookTitle, ChapterIndex: s.ChapterIndex, ChapterName: s.ChapterName,
			Day: s.Day, Seconds: s.Seconds, FirstReadAt: msToTime(s.FirstReadMS), LastReadAt: msToTime(s.LastReadMS)})
	case TargetTombstone:
		s := snap.(*tombstoneSnap)
		return store.UpsertTombstone(ctx, data.Tombstone{Kind: s.Kind, Key: s.Key, DeviceID: s.DeviceID,
			DeletedAt: msToTime(s.DeletedAtMS)})
	case TargetSource:
		s := snap.(*sourceSnap)
		return store.UpsertSource(ctx, s.Src)
	case TargetSearchKeyword:
		s := snap.(*keywordSnap)
		return store.AddSearchKeyword(ctx, s.Keyword)
	case TargetPref:
		s := snap.(*prefSnap)
		return store.SetSetting(s.Key, s.Value)
	}
	return fmt.Errorf("未知的备份目标：%s", target)
}

func deleteState(ctx context.Context, store *data.Store, target Target, ident any) error {
	switch target {
	case TargetProgress:
		s := ident.(*historySnap)
		return store.DeleteHistory(ctx, models.Ref{ID: s.BookID, SourceKey: s.SourceKey})
	case TargetCollect:
		s := ident.(*shelfSnap)
		return store.DeleteShelf(ctx, s.Book.Ref())
	case TargetSeries:
		s := ident.(*seriesSnap)
		return store.DeleteSeries(ctx, s.Name)
	case TargetBookmark:
		s := ident.(*bookmarkSnap)
		return store.DeleteBookmark(ctx, data.Bookmark{BookID: s.BookID, SourceKey: s.SourceKey,
			ChapterIndex: s.ChapterIndex, Paragraph: s.Paragraph, CharOffset: s.CharOffset})
	case TargetMarking:
		s := ident.(*markingSnap)
		return store.DeleteHighlight(ctx, data.Highlight{BookID: s.BookID, SourceKey: s.SourceKey,
			ChapterIndex: s.ChapterIndex, Paragraph: s.Paragraph, StartOffset: s.StartOffset, EndOffset: s.EndOffset})
	case TargetReadRecord:
		s := ident.(*recordSnap)
		return store.DeleteReadRecord(ctx, data.ReadRecord{DeviceID: s.DeviceID, BookID: s.BookID,
			ChapterIndex: s.ChapterIndex, Day: s.Day})
	case TargetTombstone:
		s := ident.(*tombstoneSnap)
		return store.DeleteTombstone(ctx, s.Kind, s.Key)
	case TargetSource:
		s := ident.(*sourceSnap)
		return store.DeleteSource(ctx, s.Key)
	case TargetSearchKeyword:
		s := ident.(*keywordSnap)
		return store.DeleteSearchKeyword(ctx, s.Keyword)
	case TargetPref:
		s := ident.(*prefSnap)
		return store.DeleteSetting(ctx, s.Key)
	}
	return fmt.Errorf("未知的备份目标：%s", target)
}

// ---------------------------------------------------------------------------
// Row snapshots (plain, JSON-serializable, time as unix millis)

type historySnap struct {
	BookID       string          `json:"bookId"`
	SourceKey    string          `json:"sourceKey"`
	Title        string          `json:"title"`
	CoverURL     string          `json:"coverUrl"`
	ChapterIndex int             `json:"chapterIndex"`
	ChapterCount int             `json:"chapterCount"`
	ReadCount    int             `json:"readCount"`
	Locator      *models.Locator `json:"locator,omitempty"`
	OpenedAtMS   int64           `json:"openedAtMs"`
}

type shelfSnap struct {
	Book            models.Summary `json:"book"`
	GroupName       string         `json:"groupName"`
	Note            string         `json:"note"`
	SeriesName      string         `json:"seriesName"`
	CustomCoverPath string         `json:"customCoverPath"`
	Starred         bool           `json:"starred"`
	CollectedAtMS   int64          `json:"collectedAtMs"`
}

type seriesSnap struct {
	Name        string `json:"name"`
	CreatedAtMS int64  `json:"createdAtMs"`
}

type bookmarkSnap struct {
	BookID       string `json:"bookId"`
	SourceKey    string `json:"sourceKey"`
	ChapterIndex int    `json:"chapterIndex"`
	Paragraph    int    `json:"paragraph"`
	CharOffset   int    `json:"charOffset"`
	BookTitle    string `json:"bookTitle"`
	BookAuthor   string `json:"bookAuthor"`
	BookURL      string `json:"bookUrl"`
	ChapterName  string `json:"chapterName"`
	Excerpt      string `json:"excerpt"`
	Unresolved   bool   `json:"unresolved"`
	CreatedAtMS  int64  `json:"createdAtMs"`
}

type markingSnap struct {
	BookID       string `json:"bookId"`
	SourceKey    string `json:"sourceKey"`
	ChapterIndex int    `json:"chapterIndex"`
	Paragraph    int    `json:"paragraph"`
	StartOffset  int    `json:"startOffset"`
	EndOffset    int    `json:"endOffset"`
	BookTitle    string `json:"bookTitle"`
	BookAuthor   string `json:"bookAuthor"`
	BookURL      string `json:"bookUrl"`
	ChapterName  string `json:"chapterName"`
	StyleJSON    string `json:"styleJson"`
	Note         string `json:"note"`
	Unresolved   bool   `json:"unresolved"`
	CreatedAtMS  int64  `json:"createdAtMs"`
	UpdatedAtMS  int64  `json:"updatedAtMs"`
}

type recordSnap struct {
	DeviceID     string `json:"deviceId"`
	BookID       string `json:"bookId"`
	BookTitle    string `json:"bookTitle"`
	ChapterIndex int    `json:"chapterIndex"`
	ChapterName  string `json:"chapterName"`
	Day          string `json:"day"`
	Seconds      int    `json:"seconds"`
	FirstReadMS  int64  `json:"firstReadMs"`
	LastReadMS   int64  `json:"lastReadMs"`
}

type tombstoneSnap struct {
	Kind        string `json:"kind"`
	Key         string `json:"key"`
	DeviceID    string `json:"deviceId"`
	DeletedAtMS int64  `json:"deletedAtMs"`
}

type sourceSnap struct {
	Key string            `json:"key"`
	Sig string            `json:"sig"`
	Src source.BookSource `json:"src"`
}

type keywordSnap struct {
	Keyword string `json:"keyword"`
}

type prefSnap struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func snapshotHistory(row *data.HistoryRow) any {
	if row == nil {
		return nil
	}
	return &historySnap{BookID: row.BookID, SourceKey: row.SourceKey, Title: row.Title,
		CoverURL: row.CoverURL, ChapterIndex: row.ChapterIndex, ChapterCount: row.ChapterCount,
		ReadCount: row.ReadCount, Locator: row.Locator, OpenedAtMS: snapshotTime(row.OpenedAt)}
}

func snapshotShelf(row *data.ShelfRow) any {
	if row == nil {
		return nil
	}
	return &shelfSnap{Book: row.Book, GroupName: row.GroupName, Note: row.Note,
		SeriesName: row.SeriesName, CustomCoverPath: row.CustomCoverPath, Starred: row.Starred,
		CollectedAtMS: snapshotTime(row.CollectedAt)}
}

func seriesSnapshot(ok bool, name string, createdAt time.Time) any {
	if !ok {
		return nil
	}
	return &seriesSnap{Name: name, CreatedAtMS: snapshotTime(createdAt)}
}

func snapshotBookmark(row *data.Bookmark) any {
	if row == nil {
		return nil
	}
	return &bookmarkSnap{BookID: row.BookID, SourceKey: row.SourceKey, ChapterIndex: row.ChapterIndex,
		Paragraph: row.Paragraph, CharOffset: row.CharOffset, BookTitle: row.BookTitle,
		BookAuthor: row.BookAuthor, BookURL: row.BookURL, ChapterName: row.ChapterName,
		Excerpt: row.Excerpt, Unresolved: row.Unresolved, CreatedAtMS: snapshotTime(row.CreatedAt)}
}

func snapshotMarking(row *data.Highlight) any {
	if row == nil {
		return nil
	}
	return &markingSnap{BookID: row.BookID, SourceKey: row.SourceKey, ChapterIndex: row.ChapterIndex,
		Paragraph: row.Paragraph, StartOffset: row.StartOffset, EndOffset: row.EndOffset,
		BookTitle: row.BookTitle, BookAuthor: row.BookAuthor, BookURL: row.BookURL,
		ChapterName: row.ChapterName, StyleJSON: row.StyleJSON, Note: row.Note,
		Unresolved: row.Unresolved, CreatedAtMS: snapshotTime(row.CreatedAt), UpdatedAtMS: snapshotTime(row.UpdatedAt)}
}

func snapshotRecord(row *data.ReadRecord) any {
	if row == nil {
		return nil
	}
	return &recordSnap{DeviceID: row.DeviceID, BookID: row.BookID, BookTitle: row.BookTitle,
		ChapterIndex: row.ChapterIndex, ChapterName: row.ChapterName, Day: row.Day,
		Seconds: row.Seconds, FirstReadMS: snapshotTime(row.FirstReadAt), LastReadMS: snapshotTime(row.LastReadAt)}
}

func snapshotTombstone(row *data.Tombstone) any {
	if row == nil {
		return nil
	}
	return &tombstoneSnap{Kind: row.Kind, Key: row.Key, DeviceID: row.DeviceID, DeletedAtMS: snapshotTime(row.DeletedAt)}
}

func snapshotSource(src *source.BookSource) any {
	if src == nil {
		return nil
	}
	return &sourceSnap{Key: src.Key, Sig: sourceSignature(*src), Src: *src}
}

func keywordSnapshot(ok bool, keyword string) any {
	if !ok {
		return nil
	}
	return &keywordSnap{Keyword: keyword}
}

func prefSnapshot(ok bool, key, value string) any {
	if !ok {
		return nil
	}
	return &prefSnap{Key: key, Value: value}
}

// ---------------------------------------------------------------------------
// small helpers

func snapEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if sa, ok := a.(*sourceSnap); ok {
		sb, ok2 := b.(*sourceSnap)
		return ok2 && sa.Key == sb.Key && sa.Sig == sb.Sig
	}
	return reflect.DeepEqual(a, b)
}

func snapshotTime(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func msToTime(v int64) time.Time {
	if v <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(v)
}

func decodeInto(payload map[string]any, dst any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func mapString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func parsePayloadTime(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t
	}
	return time.Time{}
}

func atoiSafe(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func nonZero(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

func histTitle(h *data.HistoryRow) string {
	if h == nil {
		return ""
	}
	return h.Title
}

func histCover(h *data.HistoryRow) string {
	if h == nil {
		return ""
	}
	return h.CoverURL
}

// mergeBookFallback fills empty fields of book from existing.
func mergeBookFallback(book, existing models.Summary) models.Summary {
	if book.SourceName == "" {
		book.SourceName = existing.SourceName
	}
	if book.Title == "" {
		book.Title = existing.Title
	}
	if book.Author == "" {
		book.Author = existing.Author
	}
	if book.CoverURL == "" {
		book.CoverURL = existing.CoverURL
	}
	if book.BookURL == "" {
		book.BookURL = existing.BookURL
	}
	if book.Intro == "" {
		book.Intro = existing.Intro
	}
	if book.Kind == "" {
		book.Kind = existing.Kind
	}
	if book.LatestChapter == "" {
		book.LatestChapter = existing.LatestChapter
	}
	if book.WordCount == "" {
		book.WordCount = existing.WordCount
	}
	return book
}
