// Package store manages OpenCrossing's PostgreSQL catalogue, favourites,
// moderation reports, and erased accounts.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/openpak/open-crossing/internal/model"
)

const migrationLockID = 2016301

const schema = `
CREATE TABLE IF NOT EXISTS items (
  code         text        PRIMARY KEY,
  display_code text        NOT NULL DEFAULT '',
  numeric_id   bigint      NOT NULL DEFAULT 0,
  category     text        NOT NULL DEFAULT '',
  title        text        NOT NULL DEFAULT '',
  subtitle     text        NOT NULL DEFAULT '',
  creator_name text        NOT NULL DEFAULT '',
  creator_code text        NOT NULL DEFAULT '',
  owner_pid    text        NOT NULL DEFAULT '',
  land_name    text        NOT NULL DEFAULT '',
  lang         text        NOT NULL DEFAULT '',
  pro          boolean     NOT NULL DEFAULT false,
  design_type  text        NOT NULL DEFAULT '',
  official     boolean     NOT NULL DEFAULT false,
  count        integer     NOT NULL DEFAULT 0,
  image_blob   text        NOT NULL DEFAULT '',
  image2_blob  text        NOT NULL DEFAULT '',
  created      timestamptz,
  updated      timestamptz,
  hidden       boolean     NOT NULL DEFAULT false,
  search       tsvector    NOT NULL DEFAULT ''::tsvector,
  seen_at      timestamptz NOT NULL DEFAULT now(),
  deleted_at   timestamptz
);
CREATE INDEX IF NOT EXISTS items_search_idx ON items USING gin (search);
CREATE INDEX IF NOT EXISTS items_cat_created_idx ON items (category, created DESC NULLS LAST) WHERE deleted_at IS NULL AND NOT hidden;
CREATE INDEX IF NOT EXISTS items_created_idx ON items (created DESC NULLS LAST) WHERE deleted_at IS NULL AND NOT hidden;
CREATE INDEX IF NOT EXISTS items_count_idx ON items (count DESC, created DESC NULLS LAST) WHERE deleted_at IS NULL AND NOT hidden;
CREATE INDEX IF NOT EXISTS items_owner_idx ON items (owner_pid) WHERE deleted_at IS NULL AND NOT hidden;
CREATE INDEX IF NOT EXISTS items_creator_code_idx ON items (creator_code) WHERE deleted_at IS NULL AND NOT hidden;

CREATE TABLE IF NOT EXISTS favourites (
  account_id text        NOT NULL CHECK (account_id <> ''),
  item_code  text        NOT NULL,
  created    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (account_id, item_code),
  FOREIGN KEY (item_code) REFERENCES items(code) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS item_reports (
  id        bigserial   PRIMARY KEY,
  item_code text        NOT NULL,
  reporter  text,
  reason    text        NOT NULL,
  created   timestamptz NOT NULL DEFAULT now(),
  reviewed  boolean     NOT NULL DEFAULT false,
  FOREIGN KEY (item_code) REFERENCES items(code) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS pending_item_report ON item_reports(item_code, reporter) WHERE NOT reviewed;

CREATE TABLE IF NOT EXISTS item_reviews (
  id        bigserial   PRIMARY KEY,
  item_code text        NOT NULL,
  reviewer  text,
  decision  text        NOT NULL,
  created   timestamptz NOT NULL DEFAULT now()
);
`

// ErrNotFound is returned when an item or creator is missing, deleted, or hidden.
var ErrNotFound = errors.New("store: not found")

// Query filters a Search call.
type Query struct {
	Q           string
	Category    string
	Pro         *bool
	OwnerPID    string
	CreatorCode string
	FavAccount  string
	Sort        string // newest (default), popular
	Limit       int
	Offset      int
}

// Report is a pending moderation report.
type Report struct {
	ID       int64
	ItemCode string
	Title    string
	Category string
	Reason   string
	Created  time.Time
}

// Review is a completed moderation decision.
type Review struct {
	ID       int64
	ItemCode string
	Decision string
	Created  time.Time
}

// Store wraps OpenCrossing's Postgres pool.
type Store struct {
	pool *pgxpool.Pool
}

// Open connects to dsn and applies idempotent schema migrations under an advisory lock.
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	s := &Store{pool: pool}
	if err := s.migrate(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database pool.
func (s *Store) Close() {
	if s != nil && s.pool != nil {
		s.pool.Close()
	}
}

func (s *Store) migrate(ctx context.Context) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrationLockID); err != nil {
		return err
	}
	defer func() { _, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, migrationLockID) }()
	_, err = conn.Exec(ctx, schema)
	return err
}

// Ping checks database reachability.
func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// ReplaceAll upserts all items from a snapshot and soft-deletes items missing
// from the snapshot.
func (s *Store) ReplaceAll(ctx context.Context, items []model.Item) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	now := time.Now().UTC()
	seen := make([]string, 0, len(items))
	for _, it := range items {
		if it.Code == "" {
			continue
		}
		seen = append(seen, it.Code)
		searchText := strings.Join([]string{
			it.Title, it.Subtitle, it.CreatorName, it.LandName,
			it.Code, it.DisplayCode, it.CreatorCode, model.FormatCode(it.CreatorCode),
			it.Category, it.DesignType,
		}, " ")
		_, err := tx.Exec(ctx, `
INSERT INTO items (
  code, display_code, numeric_id, category, title, subtitle, creator_name, creator_code,
  owner_pid, land_name, lang, pro, design_type, official, count, image_blob, image2_blob,
  created, updated, search, seen_at, deleted_at
) VALUES (
  $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,
  to_tsvector('simple', $20), $21, NULL
)
ON CONFLICT (code) DO UPDATE SET
  display_code = EXCLUDED.display_code,
  numeric_id   = EXCLUDED.numeric_id,
  category     = EXCLUDED.category,
  title        = EXCLUDED.title,
  subtitle     = EXCLUDED.subtitle,
  creator_name = EXCLUDED.creator_name,
  creator_code = EXCLUDED.creator_code,
  owner_pid    = EXCLUDED.owner_pid,
  land_name    = EXCLUDED.land_name,
  lang         = EXCLUDED.lang,
  pro          = EXCLUDED.pro,
  design_type  = EXCLUDED.design_type,
  official     = EXCLUDED.official,
  count        = EXCLUDED.count,
  image_blob   = EXCLUDED.image_blob,
  image2_blob  = EXCLUDED.image2_blob,
  created      = EXCLUDED.created,
  updated      = EXCLUDED.updated,
  search       = EXCLUDED.search,
  seen_at      = EXCLUDED.seen_at,
  deleted_at   = NULL`,
			it.Code, it.DisplayCode, int64(it.NumericID), it.Category, it.Title, it.Subtitle,
			it.CreatorName, it.CreatorCode, it.OwnerPID, it.LandName, it.Lang, it.Pro,
			it.DesignType, it.Official, it.Count, it.ImageBlob, it.Image2Blob,
			nullTime(it.Created), nullTime(it.Updated), searchText, now,
		)
		if err != nil {
			return 0, err
		}
	}

	var deleted int
	if len(seen) == 0 {
		tag, err := tx.Exec(ctx, `UPDATE items SET deleted_at=$1 WHERE deleted_at IS NULL`, now)
		if err != nil {
			return 0, err
		}
		deleted = int(tag.RowsAffected())
	} else {
		tag, err := tx.Exec(ctx, `UPDATE items SET deleted_at=$1 WHERE deleted_at IS NULL AND NOT (code = ANY($2))`, now, seen)
		if err != nil {
			return 0, err
		}
		deleted = int(tag.RowsAffected())
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return deleted, nil
}

// Counts returns live item counts per category plus "all".
func (s *Store) Counts(ctx context.Context) (map[string]int, error) {
	rows, err := s.pool.Query(ctx, `SELECT category, count(*)::int FROM items WHERE deleted_at IS NULL AND NOT hidden GROUP BY category`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{"all": 0}
	for rows.Next() {
		var cat string
		var n int
		if err := rows.Scan(&cat, &n); err != nil {
			return nil, err
		}
		out[cat] = n
		out["all"] += n
	}
	return out, rows.Err()
}

// Search queries live items.
func (s *Store) Search(ctx context.Context, q Query) ([]model.Item, int, error) {
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 24
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	where := []string{"i.deleted_at IS NULL", "NOT i.hidden"}
	args := []any{}
	add := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	join := ""
	if q.FavAccount != "" {
		join = "JOIN favourites f ON f.item_code = i.code AND f.account_id = " + add(q.FavAccount)
	}
	if model.ValidCategory(q.Category) {
		where = append(where, "i.category = "+add(q.Category))
	}
	if q.Pro != nil {
		where = append(where, "i.pro = "+add(*q.Pro))
	}
	if q.OwnerPID != "" {
		where = append(where, "i.owner_pid = "+add(q.OwnerPID))
	}
	if q.CreatorCode != "" {
		if norm := model.NormalizeCode(q.CreatorCode); norm != "" {
			where = append(where, "i.creator_code = "+add(norm))
		}
	}
	if sQ := strings.TrimSpace(q.Q); sQ != "" {
		if norm := model.NormalizeCode(sQ); norm != "" {
			p := add(norm)
			where = append(where, fmt.Sprintf("(i.code = %s OR i.creator_code = %s)", p, p))
		} else {
			p1 := add(sQ)
			p2 := add("%" + sQ + "%")
			where = append(where, fmt.Sprintf("(i.search @@ websearch_to_tsquery('simple', %s) OR i.title ILIKE %s OR i.creator_name ILIKE %s OR i.land_name ILIKE %s OR i.display_code ILIKE %s)", p1, p2, p2, p2, p2))
		}
	}

	order := "i.created DESC NULLS LAST, i.code ASC"
	if q.Sort == "popular" {
		order = "i.count DESC, i.created DESC NULLS LAST, i.code ASC"
	} else if q.FavAccount != "" {
		order = "f.created DESC, i.code ASC"
	}

	whereSQL := strings.Join(where, " AND ")
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*)::int FROM items i "+join+" WHERE "+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limP := add(q.Limit)
	offP := add(q.Offset)
	rows, err := s.pool.Query(ctx, `
SELECT i.code, i.display_code, i.numeric_id, i.category, i.title, i.subtitle,
       i.creator_name, i.creator_code, i.owner_pid, i.land_name, i.lang, i.pro,
       i.design_type, i.official, i.count, i.image_blob, i.image2_blob, i.created, i.updated
FROM items i `+join+`
WHERE `+whereSQL+`
ORDER BY `+order+`
LIMIT `+limP+` OFFSET `+offP, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]model.Item, 0, q.Limit)
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, it)
	}
	return out, total, rows.Err()
}

// Item fetches one visible item by code.
func (s *Store) Item(ctx context.Context, code string) (model.Item, error) {
	norm := model.NormalizeCode(code)
	if norm == "" {
		return model.Item{}, ErrNotFound
	}
	row := s.pool.QueryRow(ctx, `
SELECT code, display_code, numeric_id, category, title, subtitle,
       creator_name, creator_code, owner_pid, land_name, lang, pro,
       design_type, official, count, image_blob, image2_blob, created, updated
FROM items WHERE code=$1 AND deleted_at IS NULL AND NOT hidden`, norm)
	it, err := scanItem(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Item{}, ErrNotFound
	}
	return it, err
}

// Creator aggregates a creator's live listings by owner PID.
func (s *Store) Creator(ctx context.Context, pid string) (model.Creator, error) {
	var c model.Creator
	var latest *time.Time
	err := s.pool.QueryRow(ctx, `
SELECT owner_pid,
       COALESCE(MAX(creator_name) FILTER (WHERE creator_name <> ''), 'Resident'),
       COALESCE(MAX(creator_code) FILTER (WHERE creator_code LIKE 'MA%'), MAX(creator_code) FILTER (WHERE creator_code LIKE 'RA%'), ''),
       count(*)::int,
       COALESCE(SUM(count), 0)::int,
       MAX(created)
FROM items
WHERE owner_pid=$1 AND deleted_at IS NULL AND NOT hidden
GROUP BY owner_pid`, pid).Scan(&c.PID, &c.Name, &c.CreatorCode, &c.Uploads, &c.TotalCount, &latest)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Creator{}, ErrNotFound
	}
	if err != nil {
		return model.Creator{}, err
	}
	if latest != nil {
		c.Latest = *latest
	}
	return c, nil
}

// IsFavourite reports whether account has saved code.
func (s *Store) IsFavourite(ctx context.Context, account, code string) (bool, error) {
	norm := model.NormalizeCode(code)
	if norm == "" {
		return false, nil
	}
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM favourites WHERE account_id=$1 AND item_code=$2)`, account, norm).Scan(&ok)
	return ok, err
}

// SetFavourite saves or removes code from account's favourites.
func (s *Store) SetFavourite(ctx context.Context, account, code string, add bool) error {
	norm := model.NormalizeCode(code)
	if norm == "" {
		return ErrNotFound
	}
	if !add {
		_, err := s.pool.Exec(ctx, `DELETE FROM favourites WHERE account_id=$1 AND item_code=$2`, account, norm)
		return err
	}
	var visible bool
	err := s.pool.QueryRow(ctx, `WITH visible AS (
  SELECT code FROM items WHERE code=$2 AND deleted_at IS NULL AND NOT hidden
), saved AS (
  INSERT INTO favourites(account_id, item_code) SELECT $1, code FROM visible ON CONFLICT DO NOTHING
) SELECT EXISTS(SELECT FROM visible)`, account, norm).Scan(&visible)
	if err == nil && !visible {
		return ErrNotFound
	}
	return err
}

// ReportItem files a moderation report for code.
func (s *Store) ReportItem(ctx context.Context, code, account, reason string) error {
	norm := model.NormalizeCode(code)
	if norm == "" {
		return ErrNotFound
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO item_reports(item_code, reporter, reason)
SELECT code, $2, $3 FROM items WHERE code=$1 AND deleted_at IS NULL AND NOT hidden
ON CONFLICT (item_code, reporter) WHERE NOT reviewed DO UPDATE SET reason=EXCLUDED.reason`, norm, account, reason)
	return err
}

// Reports returns pending reports and recent review logs.
func (s *Store) Reports(ctx context.Context) ([]Report, []Review, error) {
	rows, err := s.pool.Query(ctx, `
SELECT r.id, r.item_code, i.title, i.category, r.reason, r.created
FROM item_reports r JOIN items i ON i.code = r.item_code
WHERE NOT r.reviewed ORDER BY r.created DESC LIMIT 50`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var reps []Report
	for rows.Next() {
		var r Report
		if err := rows.Scan(&r.ID, &r.ItemCode, &r.Title, &r.Category, &r.Reason, &r.Created); err != nil {
			return nil, nil, err
		}
		reps = append(reps, r)
	}
	rows2, err := s.pool.Query(ctx, `SELECT id, item_code, decision, created FROM item_reviews ORDER BY created DESC LIMIT 30`)
	if err != nil {
		return reps, nil, err
	}
	defer rows2.Close()
	var revs []Review
	for rows2.Next() {
		var r Review
		if err := rows2.Scan(&r.ID, &r.ItemCode, &r.Decision, &r.Created); err != nil {
			return reps, nil, err
		}
		revs = append(revs, r)
	}
	return reps, revs, nil
}

// ReviewItem resolves all pending reports on code ("hide" or "dismiss").
func (s *Store) ReviewItem(ctx context.Context, code, account, decision string) error {
	norm := model.NormalizeCode(code)
	if norm == "" {
		return ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if decision == "hide" {
		if _, err := tx.Exec(ctx, `UPDATE items SET hidden=true WHERE code=$1`, norm); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE item_reports SET reviewed=true WHERE item_code=$1 AND NOT reviewed`, norm); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO item_reviews(item_code, reviewer, decision) VALUES ($1,$2,$3)`, norm, account, decision); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// EraseAccount removes favourites and anonymizes moderation records for accountID.
func (s *Store) EraseAccount(ctx context.Context, accountID string) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `DELETE FROM favourites WHERE account_id=$1`, accountID)
	if err != nil {
		return 0, err
	}
	rows := int(tag.RowsAffected())
	for _, sql := range []string{
		`UPDATE item_reports SET reporter=NULL WHERE reporter=$1`,
		`UPDATE item_reviews SET reviewer=NULL WHERE reviewer=$1`,
	} {
		tag, err = tx.Exec(ctx, sql, accountID)
		if err != nil {
			return 0, err
		}
		rows += int(tag.RowsAffected())
	}
	return rows, tx.Commit(ctx)
}

type scanner interface {
	Scan(dest ...any) error
}

func scanItem(r scanner) (model.Item, error) {
	var it model.Item
	var numID int64
	var created, updated *time.Time
	err := r.Scan(
		&it.Code, &it.DisplayCode, &numID, &it.Category, &it.Title, &it.Subtitle,
		&it.CreatorName, &it.CreatorCode, &it.OwnerPID, &it.LandName, &it.Lang, &it.Pro,
		&it.DesignType, &it.Official, &it.Count, &it.ImageBlob, &it.Image2Blob, &created, &updated,
	)
	if err != nil {
		return model.Item{}, err
	}
	it.NumericID = uint64(numID)
	it.HasImage = it.ImageBlob != ""
	it.HasImage2 = it.Image2Blob != ""
	if created != nil {
		it.Created = created.UTC()
	}
	if updated != nil {
		it.Updated = updated.UTC()
	}
	return it, nil
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}
