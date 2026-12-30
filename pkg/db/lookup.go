package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/tychoish/dbx"
)

// SongMatch holds advisory song metadata resolved from minutes.db.
type SongMatch struct {
	Book     string `json:"book"`
	BookYear int    `json:"book_year,omitempty"`
	Page     string `json:"page"`
	Title    string `json:"title"`
	Keys     string `json:"keys,omitempty"`
	Meter    string `json:"meter,omitempty"`
	TuneBy   string `json:"tune_by,omitempty"`
	WordsBy  string `json:"words_by,omitempty"`
}

// LeaderMatch holds advisory leader identity resolved from minutes.db.
type LeaderMatch struct {
	ID            int64  `json:"id"`
	CanonicalName string `json:"canonical_name"`
	MatchedAlias  string `json:"matched_alias,omitempty"`
	AliasType     string `json:"alias_type,omitempty"`
	LessonCount   int    `json:"lesson_count,omitempty"`
}

type Lookup struct{ conn *Connection }

func NewLookup(conn *Connection) *Lookup { return &Lookup{conn: conn} }

const songColumns = `SELECT COALESCE(b.title, '') AS book, COALESCE(b.year, 0) AS bookyear,
COALESCE(bsj.page_num, '') AS page, COALESCE(s.title, '') AS title,
COALESCE(bsj.keys, '') AS keys, COALESCE(s.meter, '') AS meter,
COALESCE(s.music_attribution, '') AS tuneby, COALESCE(bsj.words_attribution, '') AS wordsby
FROM book_song_joins bsj JOIN books b ON b.id = bsj.book_id JOIN songs s ON s.id = bsj.song_id `

func (l *Lookup) ResolveSong(ctx context.Context, book, page string) (SongMatch, bool, error) {
	if l == nil || l.conn == nil || strings.TrimSpace(page) == "" {
		return SongMatch{}, false, nil
	}
	title, year := normalizeBookFilter(book)
	b := new(dbx.Builder).WithSQL(songColumns).With("WHERE LOWER(bsj.page_num) = LOWER(%?)", strings.TrimSpace(page))
	if year > 0 {
		b.With(" AND b.year = %?", year)
	} else if title != "" {
		b.With(" AND LOWER(b.title) LIKE '%%' || LOWER(%?) || '%%'", title)
	}
	b.WithSQL(" ORDER BY b.year ASC LIMIT 1")
	query, args := b.Build()
	value, err := dbx.QueryRow[SongMatch](ctx, l.conn.db.QueryContext, query, args...)
	if errors.Is(err, sql.ErrNoRows) {
		return SongMatch{}, false, nil
	}
	return value, err == nil, err
}
func (l *Lookup) SearchSongs(ctx context.Context, query string, limit int) ([]SongMatch, error) {
	if l == nil || l.conn == nil || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	query = strings.TrimSpace(query)
	if limit <= 0 {
		limit = 20
	}
	b := new(dbx.Builder).WithSQL(songColumns).With(`WHERE LOWER(bsj.page_num) LIKE LOWER(%?) || '%%'
 OR LOWER(s.title) LIKE '%%' || LOWER(%?) || '%%'
 ORDER BY CASE WHEN LOWER(bsj.page_num) = LOWER(%?) THEN 0
 WHEN LOWER(bsj.page_num) LIKE LOWER(%?) || '%%' THEN 1 ELSE 2 END,
 b.year ASC, bsj.page_num ASC LIMIT %?`, query, query, query, query, limit)
	text, args := b.Build()
	var out []SongMatch
	for value, err := range dbx.Query[SongMatch](ctx, l.conn.db.QueryContext, text, args...) {
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, nil
}

const canonicalLeaderColumns = `SELECT l.id AS id, COALESCE(l.name, '') AS canonicalname,
 '' AS matchedalias, '' AS aliastype, COALESCE(l.lesson_count, 0) AS lessoncount FROM leaders l `
const aliasLeaderColumns = `SELECT COALESCE(lna.leader_id, 0) AS id, COALESCE(lna.name, '') AS canonicalname,
 COALESCE(lna.alias, '') AS matchedalias, COALESCE(lna.type, '') AS aliastype,
 COALESCE(l.lesson_count, 0) AS lessoncount FROM leader_name_aliases lna
 LEFT JOIN leaders l ON l.id = lna.leader_id `

func (l *Lookup) ResolveLeader(ctx context.Context, name string) (LeaderMatch, bool, error) {
	if l == nil || l.conn == nil || strings.TrimSpace(name) == "" {
		return LeaderMatch{}, false, nil
	}
	name = strings.TrimSpace(name)
	for _, candidate := range []struct{ columns, filter string }{
		{canonicalLeaderColumns, "WHERE LOWER(l.name) = LOWER(%?) ORDER BY COALESCE(l.lesson_count, 0) DESC LIMIT 1"},
		{aliasLeaderColumns, "WHERE LOWER(lna.alias) = LOWER(%?) AND lna.name IS NOT NULL AND lna.name != '' ORDER BY COALESCE(l.lesson_count, 0) DESC LIMIT 1"},
	} {
		text, args := new(dbx.Builder).WithSQL(candidate.columns).With(candidate.filter, name).Build()
		value, err := dbx.QueryRow[LeaderMatch](ctx, l.conn.db.QueryContext, text, args...)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		return value, err == nil, err
	}
	return LeaderMatch{}, false, nil
}
func (l *Lookup) SearchLeaders(ctx context.Context, query string, limit int) ([]LeaderMatch, error) {
	if l == nil || l.conn == nil || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	query = strings.TrimSpace(query)
	if limit <= 0 {
		limit = 20
	}
	b := new(dbx.Builder).WithSQL(canonicalLeaderColumns).With("WHERE LOWER(l.name) LIKE '%%' || LOWER(%?) || '%%'", query).
		WithSQL(" UNION ", aliasLeaderColumns).With("WHERE LOWER(lna.alias) LIKE '%%' || LOWER(%?) || '%%' AND lna.name IS NOT NULL AND lna.name != '' ORDER BY 5 DESC, 2 ASC LIMIT %?", query, limit)
	text, args := b.Build()
	var out []LeaderMatch
	for value, err := range dbx.Query[LeaderMatch](ctx, l.conn.db.QueryContext, text, args...) {
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, nil
}
func normalizeBookFilter(book string) (titleFilter string, yearFilter int) {
	b := strings.ToLower(strings.TrimSpace(book))
	if b == "" {
		return "", 0
	}
	if strings.Contains(b, "1991") {
		return "", 1991
	}
	if strings.Contains(b, "2025") {
		return "", 2025
	}
	return strings.TrimSpace(book), 0
}
