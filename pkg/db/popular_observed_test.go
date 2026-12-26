package db

import (
	"context"
	"database/sql"
	"testing"
)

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
