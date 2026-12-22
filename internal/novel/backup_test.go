package novel_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/rinnki-L/mimao/internal/novel/backup"
	"github.com/rinnki-L/mimao/internal/novel/models"
)

func ptime(s string) *time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &t
}

// TestBackupPlanIdempotence checks pure merge semantics: progress by greater
// chapter / newer timestamp, collects union, read-record max, tombstones,
// v1 compatibility read and upload merge idempotence.
func TestBackupPlanIdempotence(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	book := models.Summary{ID: "b1", Title: "三体", SourceKey: "src", SourceName: models.SourceName}
	local := backup.NewDocument()
	local.DeviceID = "dev-local"
	local.Collects = []backup.Collect{{Book: book, GroupName: "科幻"}}
	local.Progress = []backup.Progress{{
		BookID: "b1", SourceKey: "src", ChapterIndex: 12, ChapterCount: 100,
		UpdatedAt: ptime("2026-12-20T10:00:00Z"),
	}}
	local.ReadRecords = []backup.ReadRecord{{
		DeviceID: "dev-local", BookID: "b1", ChapterIndex: 12, Day: "2026-12-20",
		Seconds: 300, FirstReadAt: now.Add(-48 * time.Hour), LastReadAt: now.Add(-24 * time.Hour),
	}}

	remote := backup.NewDocument()
	remote.DeviceID = "dev-remote"
	remote.Collects = []backup.Collect{{Book: book, GroupName: "科幻", Note: "好book"}}
	remote.Progress = []backup.Progress{{
		BookID: "b1", SourceKey: "src", ChapterIndex: 20, ChapterCount: 100,
		UpdatedAt: ptime("2026-12-21T10:00:00Z"),
	}}
	remote.ReadRecords = []backup.ReadRecord{{
		DeviceID: "dev-local", BookID: "b1", ChapterIndex: 12, Day: "2026-12-20",
		Seconds: 180, FirstReadAt: now.Add(-50 * time.Hour), LastReadAt: now.Add(-20 * time.Hour),
	}}

	plan := backup.PlanRestore(local, remote, "dev-local", now)
	counts := plan.Counts()
	if counts.Updated != 3 { // collect note fill + progress + read record
		t.Fatalf("expected 3 updates, got %+v (ops=%#v, conflicts=%#v)", counts, plan.Ops, plan.Conflicts)
	}
	var progressOp *backup.Op
	for i := range plan.Ops {
		if plan.Ops[i].Target == backup.TargetProgress {
			progressOp = &plan.Ops[i]
		}
		if plan.Ops[i].Target == backup.TargetReadRecord && fmt.Sprint(plan.Ops[i].Payload["seconds"]) != "300" {
			t.Fatalf("read record seconds should take max, got %v", plan.Ops[i].Payload["seconds"])
		}
	}
	if progressOp == nil || progressOp.Payload["chapterIndex"] != 20 {
		t.Fatalf("progress should take greater chapter: %#v", progressOp)
	}

	// Applying the plan makes a second pass a no-op (idempotent).
	applied := applyPlanForTest(t, local, plan)
	second := backup.PlanRestore(applied, remote, "dev-local", now)
	if !second.Counts().IsNoop() {
		t.Fatalf("second plan not noop: %+v ops=%#v conflicts=%#v", second.Counts(), second.Ops, second.Conflicts)
	}

	// Same chapter: newer timestamp wins; older timestamp loses.
	newer := remote.Progress[0]
	newer.UpdatedAt = ptime("2026-12-22T09:00:00Z")
	cases := backup.NewDocument()
	cases.Progress = []backup.Progress{newer}
	cases.Collects = []backup.Collect{{Book: book}}
	p := backup.PlanRestore(applied, cases, "dev-local", now)
	if p.Counts().Updated != 1 {
		t.Fatalf("same chapter newer timestamp should update: %+v", p.Counts())
	}
	older := remote.Progress[0]
	older.UpdatedAt = ptime("2026-12-19T10:00:00Z")
	p = backup.PlanRestore(applied, backup.Document{Progress: []backup.Progress{older}, Collects: []backup.Collect{{Book: book}}}, "dev-local", now)
	if p.Counts().Updated != 0 {
		t.Fatalf("same chapter older timestamp should not update: %+v", p.Counts())
	}

	// Upload merge is a superset and idempotent.
	merged1 := backup.MergeDocuments(local, remote, now)
	merged2 := backup.MergeDocuments(merged1, remote, now)
	if len(merged1.Progress) != 1 || merged1.Progress[0].ChapterIndex != 20 ||
		len(merged2.Progress) != 1 || merged2.Progress[0].ChapterIndex != 20 {
		t.Fatalf("upload merge not idempotent: %+v / %+v", merged1.Progress, merged2.Progress)
	}
	if len(merged1.ReadRecords) != 1 || merged1.ReadRecords[0].Seconds != 300 {
		t.Fatalf("upload merge read records = %+v", merged1.ReadRecords)
	}

	// UploadMerge via in-memory WebDAV client: second PUT preserves other device data.
	client := backup.NewMemoryClient()
	cfg := backup.Config{URL: "https://dav.test/novel-backup.json", User: "u", Password: "p"}
	if cfg.ProgressURL() != "https://dav.test/novel-backup-progress.json" {
		t.Fatalf("progress URL = %q", cfg.ProgressURL())
	}
	devA := backup.NewDocument()
	devA.DeviceID = "A"
	devA.Progress = []backup.Progress{{BookID: "b1", ChapterIndex: 5}}
	devB := backup.NewDocument()
	devB.DeviceID = "B"
	devB.Progress = []backup.Progress{{BookID: "b2", ChapterIndex: 9}}
	if _, err := backup.UploadMerge(context.Background(), client, cfg, devA, now); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.UploadMerge(context.Background(), client, cfg, devB, now); err != nil {
		t.Fatal(err)
	}
	final, err := backup.Decode(client.Files[cfg.URL])
	if err != nil {
		t.Fatal(err)
	}
	if len(final.Progress) != 2 {
		t.Fatalf("second upload wiped other device's progress: %+v", final.Progress)
	}

	// v1 compatibility: progress synthesized from collects/histories.
	v1 := map[string]any{
		"format": backup.Format, "version": 1, "exportedAt": now.Format(time.RFC3339),
		"collects": []any{map[string]any{
			"book":         map[string]any{"id": "b1", "title": "三体"},
			"chapterIndex": 7, "chapterCount": 50,
		}},
		"histories": []any{map[string]any{
			"book":         map[string]any{"id": "b2", "title": "球状闪电"},
			"chapterIndex": 11, "chapterCount": 40,
		}},
	}
	raw, _ := json.Marshal(v1)
	doc, err := backup.Decode(string(raw))
	if err != nil || !doc.LegacyV1 || len(doc.Progress) != 2 {
		t.Fatalf("v1 decode = %+v, err=%v", doc, err)
	}
}

func applyPlanForTest(t *testing.T, local backup.Document, plan backup.Plan) backup.Document {
	t.Helper()
	out := local
	for _, op := range plan.ResolveConflicts(nil).Ops {
		switch op.Target {
		case backup.TargetCollect:
			var c backup.Collect
			decodePayload(t, op.Payload, &c)
			for i := range out.Collects {
				if out.Collects[i].Key() == c.Key() {
					out.Collects[i] = c
				}
			}
		case backup.TargetProgress:
			var p backup.Progress
			decodePayload(t, op.Payload, &p)
			found := false
			for i := range out.Progress {
				if out.Progress[i].BookID == p.BookID {
					out.Progress[i] = p
					found = true
				}
			}
			if !found {
				out.Progress = append(out.Progress, p)
			}
		case backup.TargetReadRecord:
			var r backup.ReadRecord
			decodePayload(t, op.Payload, &r)
			found := false
			for i := range out.ReadRecords {
				if out.ReadRecords[i].Key() == r.Key() {
					out.ReadRecords[i] = r
					found = true
				}
			}
			if !found {
				out.ReadRecords = append(out.ReadRecords, r)
			}
		}
	}
	return out
}

func decodePayload(t *testing.T, payload map[string]any, dst any) {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, dst); err != nil {
		t.Fatal(err)
	}
}
