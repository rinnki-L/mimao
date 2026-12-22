package data

import (
	"context"
	"database/sql"
	"regexp"
	"time"
)

// LocalBookRow is the persisted snapshot of an imported local book.
type LocalBookRow struct {
	ID           string
	Path         string
	Title        string
	Author       string
	Format       string
	Encoding     string
	ByteSize     int64
	ChapterCount int
	TOCJSON      string
	AddedAt      time.Time
}

func (s *Store) UpsertLocalBook(ctx context.Context, row LocalBookRow) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO novel_local_books (id, path, title, author, format, encoding, byte_size,
			chapter_count, toc_json, added_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			path=excluded.path, title=excluded.title, author=excluded.author,
			format=excluded.format, encoding=excluded.encoding, byte_size=excluded.byte_size,
			chapter_count=excluded.chapter_count, toc_json=excluded.toc_json`,
		row.ID, row.Path, row.Title, row.Author, row.Format, row.Encoding, row.ByteSize,
		row.ChapterCount, row.TOCJSON, ms(row.AddedAt))
	return err
}

func (s *Store) LocalBook(ctx context.Context, id string) (*LocalBookRow, error) {
	var row LocalBookRow
	var added int64
	err := s.db.QueryRowContext(ctx, `
		SELECT id, path, title, author, format, encoding, byte_size, chapter_count, toc_json, added_at
		FROM novel_local_books WHERE id = ?`, id).
		Scan(&row.ID, &row.Path, &row.Title, &row.Author, &row.Format, &row.Encoding,
			&row.ByteSize, &row.ChapterCount, &row.TOCJSON, &added)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	row.AddedAt = timeFromMS(added)
	return &row, nil
}

func (s *Store) ListLocalBooks(ctx context.Context) ([]LocalBookRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, path, title, author, format, encoding,
		byte_size, chapter_count, toc_json, added_at FROM novel_local_books ORDER BY added_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LocalBookRow
	for rows.Next() {
		var row LocalBookRow
		var added int64
		if err := rows.Scan(&row.ID, &row.Path, &row.Title, &row.Author, &row.Format,
			&row.Encoding, &row.ByteSize, &row.ChapterCount, &row.TOCJSON, &added); err != nil {
			return nil, err
		}
		row.AddedAt = timeFromMS(added)
		out = append(out, row)
	}
	return out, rows.Err()
}

func (s *Store) DeleteLocalBook(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM novel_local_books WHERE id = ?`, id)
	return err
}

// TxtTocRule is a user-editable TXT chapter heading rule.
type TxtTocRule struct {
	ID        int64
	Name      string
	Pattern   string
	Enabled   bool
	Builtin   bool
	SortOrder int
}

func (t TxtTocRule) Compile() (*regexp.Regexp, error) {
	return regexp.Compile(t.Pattern)
}

// DefaultTxtRules mirrors lib/novel/local/local_txt.dart's builtin rules.
var DefaultTxtRules = []TxtTocRule{
	{Name: "第 X 章（中/阿拉伯数字）", Pattern: `^\s*(?:正文\s*)?第\s*[0-9０-９一二三四五六七八九十百千万零〇两]+\s*[章节回话]\s*[^\s]{0,30}$`, Enabled: true, Builtin: true, SortOrder: 0},
	{Name: "第 X 卷 / 集 / 部", Pattern: `^\s*第\s*[0-9０-９一二三四五六七八九十百千万零〇两]+\s*[卷集部篇]\s*[^\s]{0,30}$`, Enabled: true, Builtin: true, SortOrder: 1},
	{Name: "第 X 章 · 副标题带冒号", Pattern: `^\s*第\s*[0-9０-９一二三四五六七八九十百千万零〇两]+\s*[章节][:：、\s].*$`, Enabled: true, Builtin: true, SortOrder: 2},
	{Name: "纯数字章号（1. / 001 标题）", Pattern: `^\s*[0-9]{1,5}[.、．]\s*\S.{0,30}$`, Enabled: true, Builtin: true, SortOrder: 3},
	{Name: "序章 / 楔子 / 尾声 / 番外", Pattern: `^\s*(?:序章|序言|楔子|引子|尾声|后记|终章|番外)[\s:：、].{0,30}$`, Enabled: true, Builtin: true, SortOrder: 4},
	{Name: "Chapter N（英文章节）", Pattern: `^\s*Chapter\s+\d{1,5}\b.{0,30}$`, Enabled: true, Builtin: true, SortOrder: 5},
}

func (s *Store) LoadTxtRules(ctx context.Context) ([]TxtTocRule, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, pattern, enabled, builtin, sort_order
		FROM novel_txt_rules ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TxtTocRule
	for rows.Next() {
		var r TxtTocRule
		var enabled, builtin int
		if err := rows.Scan(&r.ID, &r.Name, &r.Pattern, &enabled, &builtin, &r.SortOrder); err != nil {
			return nil, err
		}
		r.Enabled, r.Builtin = enabled != 0, builtin != 0
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		for _, r := range DefaultTxtRules {
			if _, err := s.SaveTxtRule(ctx, r); err != nil {
				return nil, err
			}
		}
		return s.LoadTxtRules(ctx)
	}
	return out, nil
}

func (s *Store) SaveTxtRule(ctx context.Context, r TxtTocRule) (TxtTocRule, error) {
	now := ms(time.Now())
	if r.ID == 0 {
		res, err := s.db.ExecContext(ctx, `INSERT INTO novel_txt_rules (name, pattern, enabled, builtin, sort_order, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)`, r.Name, r.Pattern, boolInt(r.Enabled), boolInt(r.Builtin), r.SortOrder, now)
		if err != nil {
			return r, err
		}
		r.ID, _ = res.LastInsertId()
		return r, nil
	}
	_, err := s.db.ExecContext(ctx, `UPDATE novel_txt_rules SET name=?, pattern=?, enabled=?, sort_order=?, updated_at=? WHERE id=?`,
		r.Name, r.Pattern, boolInt(r.Enabled), r.SortOrder, now, r.ID)
	return r, err
}

func (s *Store) DeleteTxtRule(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM novel_txt_rules WHERE id = ?`, id)
	return err
}
