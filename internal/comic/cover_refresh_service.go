package comic

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"strings"

	// Register decoders so a cover in any common format is really decoded
	// (one frame), not merely header-checked. webp/bmp/tiff come from x/image.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"github.com/rinnki-L/mimao/internal/comic/data"
)

// CoverRefreshOutcome is the result of one cover-refresh attempt.
type CoverRefreshOutcome string

const (
	// CoverRefreshUpdated means the new cover decoded cleanly and was written
	// back to the tracked rows (and the shelf projection re-synced).
	CoverRefreshUpdated CoverRefreshOutcome = "updated"
	// CoverRefreshUnchanged means every tracked row already shows the target
	// URL, so no fetch happened.
	CoverRefreshUnchanged CoverRefreshOutcome = "unchanged"
	// CoverRefreshSkipped means there was nothing to refresh (local comic, empty
	// URL, or the comic is not tracked in any internal row).
	CoverRefreshSkipped CoverRefreshOutcome = "skipped"
	// CoverRefreshRejected means the bytes were fetched but failed to decode; the
	// old cover is kept.
	CoverRefreshRejected CoverRefreshOutcome = "rejected"
	// CoverRefreshFailed means fetching the bytes failed; the old cover is kept.
	CoverRefreshFailed CoverRefreshOutcome = "failed"
)

// DefaultCoverValidate really decodes one frame from the image bytes. A header-
// only check is not enough: half a file can pass DecodeConfig yet be unusable,
// so a freshly downloaded cover that fails here must never replace a good one.
func DefaultCoverValidate(data []byte) error {
	if len(data) == 0 {
		return errors.New("comic: 空图片字节")
	}
	_, _, err := image.Decode(bytes.NewReader(data))
	return err
}

// ComicCoverRefreshService verifies a candidate cover by actually decoding it,
// then writes the surviving URL back into the comic's internal cover rows
// (favorites / history / read-later) and re-syncs the unified shelf projection.
//
// It only touches comics that are already tracked (any of the three internal
// rows exists); a merely "looked at" comic never triggers a network request.
// A fetch failure or decode failure keeps the old cover.
type ComicCoverRefreshService struct {
	DB *data.DB

	// Fetch returns the raw bytes of a cover URL. Production fetches through the
	// cookie-jar WebClient; tests inject a fake so no network is touched.
	Fetch func(ctx context.Context, url string) ([]byte, error)
	// Validate decodes one frame. Nil uses DefaultCoverValidate.
	Validate func(data []byte) error
}

// Refresh attempts to adopt coverURL for ref. Outcomes follow the Flutter
// ComicCoverRefreshOutcome semantics.
func (s *ComicCoverRefreshService) Refresh(ctx context.Context, ref data.Ref, coverURL string) (CoverRefreshOutcome, error) {
	if s == nil || s.DB == nil {
		return CoverRefreshSkipped, errors.New("comic: 封面刷新服务未初始化")
	}
	// Local comics store a module-private coverPath, never the public cover_url,
	// and never touch the network.
	if ref.SourceName == data.LocalSource {
		return CoverRefreshSkipped, nil
	}
	target := strings.TrimSpace(coverURL)
	if target == "" {
		return CoverRefreshSkipped, nil
	}

	rows, err := s.loadRows(ctx, ref)
	if err != nil {
		return CoverRefreshFailed, err
	}
	if !rows.any() {
		// Untracked comic: no row to refresh, so do not fetch.
		return CoverRefreshSkipped, nil
	}
	if rows.allMatch(target) {
		return CoverRefreshUnchanged, nil
	}

	if s.Fetch == nil {
		return CoverRefreshFailed, errors.New("comic: 封面刷新缺少取字节实现")
	}
	dataBytes, err := s.Fetch(ctx, target)
	if err != nil {
		return CoverRefreshFailed, nil // keep old cover
	}
	if len(dataBytes) == 0 {
		return CoverRefreshFailed, nil
	}
	validate := s.Validate
	if validate == nil {
		validate = DefaultCoverValidate
	}
	if err := validate(dataBytes); err != nil {
		return CoverRefreshRejected, nil // keep old cover
	}

	if err := s.writeBack(ctx, ref, rows, target); err != nil {
		return CoverRefreshFailed, err
	}
	// Re-derive the shelf projection from the authoritative internal rows.
	if err := data.SyncComicProjection(ctx, s.DB, ref); err != nil {
		return CoverRefreshUpdated, err
	}
	return CoverRefreshUpdated, nil
}

// coverRows records which internal cover tables exist for a ref and their
// current cover_url.
type coverRows struct {
	favExists       bool
	favCover        string
	historyExists   bool
	historyCover    string
	readLaterExists bool
	readLaterCover  string
}

func (r coverRows) any() bool {
	return r.favExists || r.historyExists || r.readLaterExists
}

// allMatch reports whether every existing row already shows target (absent rows
// count as matching, mirroring `?? target` in the Flutter original).
func (r coverRows) allMatch(target string) bool {
	if r.favExists && r.favCover != target {
		return false
	}
	if r.historyExists && r.historyCover != target {
		return false
	}
	if r.readLaterExists && r.readLaterCover != target {
		return false
	}
	return true
}

func (s *ComicCoverRefreshService) loadRows(ctx context.Context, ref data.Ref) (coverRows, error) {
	var rows coverRows
	var err error
	if rows.favExists, rows.favCover, err = s.oneCover(ctx, "comic_favorites", ref); err != nil {
		return rows, err
	}
	if rows.historyExists, rows.historyCover, err = s.oneCover(ctx, "comic_history", ref); err != nil {
		return rows, err
	}
	if rows.readLaterExists, rows.readLaterCover, err = s.oneCover(ctx, "comic_read_later", ref); err != nil {
		return rows, err
	}
	return rows, nil
}

// oneCover reads cover_url from one internal table. table is a package constant
// (never user input), so string interpolation is safe here.
func (s *ComicCoverRefreshService) oneCover(ctx context.Context, table string, ref data.Ref) (bool, string, error) {
	var cover string
	err := s.DB.DB().QueryRowContext(ctx,
		"SELECT cover_url FROM "+table+" WHERE id = ? AND source_name = ?",
		ref.ID, ref.SourceName).Scan(&cover)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	return true, cover, nil
}

func (s *ComicCoverRefreshService) writeBack(ctx context.Context, ref data.Ref, rows coverRows, target string) error {
	tx, err := s.DB.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	set := func(table string) error {
		_, err := tx.ExecContext(ctx,
			"UPDATE "+table+" SET cover_url = ? WHERE id = ? AND source_name = ?",
			target, ref.ID, ref.SourceName)
		return err
	}
	if rows.favExists {
		if err := set("comic_favorites"); err != nil {
			return err
		}
	}
	if rows.historyExists {
		if err := set("comic_history"); err != nil {
			return err
		}
	}
	if rows.readLaterExists {
		if err := set("comic_read_later"); err != nil {
			return err
		}
	}
	return tx.Commit()
}
