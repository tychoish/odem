package db

import (
	"context"
	"database/sql"
	"reflect"
	"strings"
	"testing"
)

func TestPopularAsObservedFixture(t *testing.T) {
	database, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	database.SetMaxOpenConns(1)
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})
	const fixture = `
CREATE TABLE leaders (id INTEGER PRIMARY KEY, name TEXT);
CREATE TABLE leader_name_aliases (alias TEXT, name TEXT, leader_id INTEGER);
CREATE TABLE leader_song_attendance (leader_id INTEGER, song_id INTEGER, attendance_count INTEGER);
CREATE INDEX lsa_leader_song ON leader_song_attendance(leader_id, song_id, attendance_count);
CREATE TABLE songs (id INTEGER PRIMARY KEY, title TEXT);
CREATE TABLE book_song_joins (song_id INTEGER, book_id INTEGER, page_num TEXT, keys TEXT);
INSERT INTO leaders VALUES (1, 'Canonical'), (2, 'Alias'), (3, 'Fallback'), (4, NULL), (5, 'Other');
INSERT INTO leader_name_aliases VALUES ('Alias', 'Zebra', 2), ('Alias', 'Canonical', 2), ('Fallback', 'Ignored', NULL);
INSERT INTO songs VALUES (1, 'First'), (2, 'Second'), (3, 'Third');
INSERT INTO book_song_joins VALUES (1, 2, '1', 'C'), (2, 2, '2', 'D'), (3, 1, '3', 'E');
INSERT INTO leader_song_attendance VALUES (1, 1, 10), (1, 2, 30), (1, 3, 999), (2, 1, 20), (3, 1, 5), (4, 1, 7), (5, 1, 1000);`
	if _, err := database.Exec(fixture); err != nil {
		t.Fatal(err)
	}
	conn := &Connection{db: database}
	for _, tt := range []struct {
		name  string
		limit int
		pages []string
	}{
		{"Canonical", 0, []string{"2", "1", "1"}},
		{"Canonical", 2, []string{"2", "1"}},
		{"Alias", 0, nil},
		{"Zebra", 0, nil},
		{"Fallback", 0, []string{"1"}},
		{"Ignored", 0, nil},
		{"", 0, []string{"1"}},
		{"Missing", 0, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var pages []string
			for row, err := range conn.PopularAsObserved(context.Background(), tt.name, tt.limit) {
				if err != nil {
					t.Fatal(err)
				}
				pages = append(pages, row.PageNum)
			}
			if !reflect.DeepEqual(pages, tt.pages) {
				t.Fatalf("got %v; want %v", pages, tt.pages)
			}
		})
	}
	t.Run("IndexedAttendanceLookup", func(t *testing.T) {
		rows, err := database.Query("EXPLAIN QUERY PLAN "+popularAsObservedQuery, "Canonical", 5)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := rows.Close(); err != nil {
				t.Errorf("close rows: %v", err)
			}
		}()
		indexed := false
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			t.Log(detail)
			if strings.Contains(detail, "SEARCH lsa") && strings.Contains(detail, "leader_id=?") {
				indexed = true
			}
			if strings.Contains(detail, "SCAN lsa") {
				t.Error("query scans all attendance rows")
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if !indexed {
			t.Error("query does not look up attendance by leader ID")
		}
	})
}

func TestPopularAsObservedNames(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`
 CREATE TABLE leaders (id INTEGER PRIMARY KEY, name TEXT);
 CREATE TABLE leader_name_aliases (alias TEXT, name TEXT, leader_id INTEGER);
 CREATE TABLE leader_song_attendance (leader_id INTEGER, song_id INTEGER, attendance_count INTEGER);
 CREATE INDEX lsa_leader_song ON leader_song_attendance(leader_id, song_id, attendance_count);
 CREATE TABLE songs (id INTEGER PRIMARY KEY, title TEXT);
 CREATE TABLE book_song_joins (song_id INTEGER, book_id INTEGER, page_num TEXT, keys TEXT);
 INSERT INTO leaders VALUES (1,'Canonical'), (2,'Alias'), (3,'Other');
 INSERT INTO leader_name_aliases VALUES ('Alias','Canonical',2), ('Alias','Canonical',2), ('Other','Ignored',NULL);
 INSERT INTO songs VALUES (1,'First'), (2,'Second');
 INSERT INTO book_song_joins VALUES (1,2,'1','C'), (2,2,'2','D');
 INSERT INTO leader_song_attendance VALUES (1,1,10), (2,2,5), (3,1,3);
 `)
	if err != nil {
		t.Fatal(err)
	}
	conn := &Connection{db: db}
	for _, tc := range []struct {
		name  string
		limit int
		pages string
	}{
		{"Canonical", 5, "12"}, {"Canonical", 1, "1"}, {"Alias", 5, ""}, {"Other", 5, "1"}, {"Missing", 5, ""},
	} {
		t.Run(tc.name+"/"+tc.pages, func(t *testing.T) {
			pages := ""
			for row, err := range conn.PopularAsObserved(context.Background(), tc.name, tc.limit) {
				if err != nil {
					t.Fatal(err)
				}
				pages += row.PageNum
			}
			if pages != tc.pages {
				t.Errorf("got pages %q, want %q", pages, tc.pages)
			}
		})
	}
}
