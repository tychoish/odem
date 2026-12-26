package secretary

import (
	"context"
	"github.com/tychoish/odem/pkg/secretary/sqlite"
)

type Store = sqlite.Store

var (
	ErrVersionConflict = sqlite.ErrVersionConflict
	ErrInvalidRedline  = sqlite.ErrInvalidRedline
	ErrSingingNotFound = sqlite.ErrSingingNotFound
)

func Open(ctx context.Context, path string) (*Store, error) { return sqlite.Open(ctx, path) }
