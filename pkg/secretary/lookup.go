package secretary

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/tychoish/odem/pkg/db"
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

// Lookup wraps an optional read-only *db.Connection for advisory song and
// leader resolution against minutes.db.
type Lookup struct {
	conn *db.Connection
}

// NewLookup returns a Lookup backed by conn. When conn is nil, all lookup
// methods return empty/not-found results without error.
func NewLookup(conn *db.Connection) *Lookup {
	return &Lookup{conn: conn}
}

// ResolveSong looks up a song by book label (e.g. "Denson 1991", "2025",
// "The Sacred Harp: 1991 Edition") and page number (e.g. "47b").
func (l *Lookup) ResolveSong(ctx context.Context, book, page string) (SongMatch, bool, error) {
	if l == nil || l.conn == nil {
		return SongMatch{}, false, nil
	}
	page = strings.TrimSpace(page)
	if page == "" {
		return SongMatch{}, false, nil
	}
	bookFilter, yearFilter := normalizeBookFilter(book)

	var (
		rows *sql.Rows
		err  error
	)
	if yearFilter > 0 {
		rows, err = l.conn.QueryContext(ctx, `
			SELECT COALESCE(b.title, ''), COALESCE(b.year, 0), COALESCE(bsj.page_num, ''),
			       COALESCE(s.title, ''), COALESCE(bsj.keys, ''), COALESCE(s.meter, ''),
			       COALESCE(s.music_attribution, ''), COALESCE(bsj.words_attribution, '')
			FROM book_song_joins bsj
			JOIN books b ON b.id = bsj.book_id
			JOIN songs s ON s.id = bsj.song_id
			WHERE LOWER(bsj.page_num) = LOWER(?) AND b.year = ?
			LIMIT 1`, page, yearFilter)
	} else if bookFilter != "" {
		rows, err = l.conn.QueryContext(ctx, `
			SELECT COALESCE(b.title, ''), COALESCE(b.year, 0), COALESCE(bsj.page_num, ''),
			       COALESCE(s.title, ''), COALESCE(bsj.keys, ''), COALESCE(s.meter, ''),
			       COALESCE(s.music_attribution, ''), COALESCE(bsj.words_attribution, '')
			FROM book_song_joins bsj
			JOIN books b ON b.id = bsj.book_id
			JOIN songs s ON s.id = bsj.song_id
			WHERE LOWER(bsj.page_num) = LOWER(?) AND LOWER(b.title) LIKE '%' || LOWER(?) || '%'
			ORDER BY b.year ASC
			LIMIT 1`, page, bookFilter)
	} else {
		rows, err = l.conn.QueryContext(ctx, `
			SELECT COALESCE(b.title, ''), COALESCE(b.year, 0), COALESCE(bsj.page_num, ''),
			       COALESCE(s.title, ''), COALESCE(bsj.keys, ''), COALESCE(s.meter, ''),
			       COALESCE(s.music_attribution, ''), COALESCE(bsj.words_attribution, '')
			FROM book_song_joins bsj
			JOIN books b ON b.id = bsj.book_id
			JOIN songs s ON s.id = bsj.song_id
			WHERE LOWER(bsj.page_num) = LOWER(?)
			ORDER BY b.year ASC
			LIMIT 1`, page)
	}
	if err != nil {
		return SongMatch{}, false, fmt.Errorf("secretary: resolve song %q/%q: %w", book, page, err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return SongMatch{}, false, fmt.Errorf("secretary: resolve song rows: %w", err)
		}
		return SongMatch{}, false, nil
	}
	m, err := scanSongMatch(rows)
	if err != nil {
		return SongMatch{}, false, err
	}
	return m, true, nil
}

// SearchSongs searches songs by page prefix or title substring.
func (l *Lookup) SearchSongs(ctx context.Context, query string, limit int) ([]SongMatch, error) {
	if l == nil || l.conn == nil {
		return nil, nil
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}

	rows, err := l.conn.QueryContext(ctx, `
		SELECT COALESCE(b.title, ''), COALESCE(b.year, 0), COALESCE(bsj.page_num, ''),
		       COALESCE(s.title, ''), COALESCE(bsj.keys, ''), COALESCE(s.meter, ''),
		       COALESCE(s.music_attribution, ''), COALESCE(bsj.words_attribution, '')
		FROM book_song_joins bsj
		JOIN books b ON b.id = bsj.book_id
		JOIN songs s ON s.id = bsj.song_id
		WHERE LOWER(bsj.page_num) LIKE LOWER(?) || '%'
		   OR LOWER(s.title) LIKE '%' || LOWER(?) || '%'
		ORDER BY
		    CASE WHEN LOWER(bsj.page_num) = LOWER(?) THEN 0
		         WHEN LOWER(bsj.page_num) LIKE LOWER(?) || '%' THEN 1
		         ELSE 2 END,
		    b.year ASC, bsj.page_num ASC
		LIMIT ?`, query, query, query, query, limit)
	if err != nil {
		return nil, fmt.Errorf("secretary: search songs %q: %w", query, err)
	}
	defer func() { _ = rows.Close() }()

	var out []SongMatch
	for rows.Next() {
		m, err := scanSongMatch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("secretary: search songs rows: %w", err)
	}
	return out, nil
}

// ResolveLeader resolves an exact leader name or known alias to its canonical
// leader record in minutes.db.
func (l *Lookup) ResolveLeader(ctx context.Context, name string) (LeaderMatch, bool, error) {
	if l == nil || l.conn == nil {
		return LeaderMatch{}, false, nil
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return LeaderMatch{}, false, nil
	}

	// First check exact canonical leader name.
	rows, err := l.conn.QueryContext(ctx, `
		SELECT l.id, COALESCE(l.name, ''), COALESCE(l.lesson_count, 0)
		FROM leaders l
		WHERE LOWER(l.name) = LOWER(?)
		ORDER BY COALESCE(l.lesson_count, 0) DESC
		LIMIT 1`, name)
	if err != nil {
		return LeaderMatch{}, false, fmt.Errorf("secretary: resolve leader %q: %w", name, err)
	}
	defer func() { _ = rows.Close() }()

	if rows.Next() {
		var m LeaderMatch
		if err := rows.Scan(&m.ID, &m.CanonicalName, &m.LessonCount); err != nil {
			return LeaderMatch{}, false, fmt.Errorf("secretary: scan leader: %w", err)
		}
		return m, true, nil
	}
	if err := rows.Err(); err != nil {
		return LeaderMatch{}, false, fmt.Errorf("secretary: resolve leader rows: %w", err)
	}
	_ = rows.Close()

	// Fall back to leader_name_aliases.
	arows, err := l.conn.QueryContext(ctx, `
		SELECT COALESCE(lna.leader_id, 0), COALESCE(lna.name, ''), COALESCE(lna.alias, ''),
		       COALESCE(lna.type, ''), COALESCE(l.lesson_count, 0)
		FROM leader_name_aliases lna
		LEFT JOIN leaders l ON l.id = lna.leader_id
		WHERE LOWER(lna.alias) = LOWER(?) AND lna.name IS NOT NULL AND lna.name != ''
		ORDER BY COALESCE(l.lesson_count, 0) DESC
		LIMIT 1`, name)
	if err != nil {
		return LeaderMatch{}, false, fmt.Errorf("secretary: resolve leader alias %q: %w", name, err)
	}
	defer func() { _ = arows.Close() }()

	if !arows.Next() {
		if err := arows.Err(); err != nil {
			return LeaderMatch{}, false, fmt.Errorf("secretary: resolve leader alias rows: %w", err)
		}
		return LeaderMatch{}, false, nil
	}
	var m LeaderMatch
	if err := arows.Scan(&m.ID, &m.CanonicalName, &m.MatchedAlias, &m.AliasType, &m.LessonCount); err != nil {
		return LeaderMatch{}, false, fmt.Errorf("secretary: scan leader alias: %w", err)
	}
	return m, true, nil
}

// SearchLeaders searches canonical leaders and aliases matching query.
func (l *Lookup) SearchLeaders(ctx context.Context, query string, limit int) ([]LeaderMatch, error) {
	if l == nil || l.conn == nil {
		return nil, nil
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}

	rows, err := l.conn.QueryContext(ctx, `
		SELECT l.id, COALESCE(l.name, ''), '', '', COALESCE(l.lesson_count, 0)
		FROM leaders l
		WHERE LOWER(l.name) LIKE '%' || LOWER(?) || '%'
		UNION
		SELECT COALESCE(lna.leader_id, 0), COALESCE(lna.name, ''), COALESCE(lna.alias, ''),
		       COALESCE(lna.type, ''), COALESCE(l.lesson_count, 0)
		FROM leader_name_aliases lna
		LEFT JOIN leaders l ON l.id = lna.leader_id
		WHERE LOWER(lna.alias) LIKE '%' || LOWER(?) || '%'
		  AND lna.name IS NOT NULL AND lna.name != ''
		ORDER BY 5 DESC, 2 ASC
		LIMIT ?`, query, query, limit)
	if err != nil {
		return nil, fmt.Errorf("secretary: search leaders %q: %w", query, err)
	}
	defer func() { _ = rows.Close() }()

	var out []LeaderMatch
	for rows.Next() {
		var m LeaderMatch
		if err := rows.Scan(&m.ID, &m.CanonicalName, &m.MatchedAlias, &m.AliasType, &m.LessonCount); err != nil {
			return nil, fmt.Errorf("secretary: scan leader search: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("secretary: search leaders rows: %w", err)
	}
	return out, nil
}

func scanSongMatch(rows *sql.Rows) (SongMatch, error) {
	var m SongMatch
	if err := rows.Scan(&m.Book, &m.BookYear, &m.Page, &m.Title, &m.Keys, &m.Meter, &m.TuneBy, &m.WordsBy); err != nil {
		return SongMatch{}, fmt.Errorf("secretary: scan song match: %w", err)
	}
	return m, nil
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
