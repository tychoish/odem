package secretary

import "github.com/tychoish/odem/pkg/db"

type SongMatch = db.SongMatch
type LeaderMatch = db.LeaderMatch
type Lookup = db.Lookup

func NewLookup(conn *db.Connection) *Lookup { return db.NewLookup(conn) }
