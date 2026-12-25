package secretary

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
)

// ExportCSV writes the folded singing projection as a flat normalized CSV table
// suitable for proofreading, archival, or round-trip import via ImportCSV.
func ExportCSV(w io.Writer, proj *Projection) error {
	if proj == nil {
		return fmt.Errorf("secretary: nil projection")
	}
	cw := csv.NewWriter(w)
	for row := range projectionRows(proj) {
		if err := cw.Write(row); err != nil {
			return fmt.Errorf("secretary: write csv row: %w", err)
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return fmt.Errorf("secretary: flush csv: %w", err)
	}
	return nil
}

// ImportCSV reads rows from r, diffs them against the current folded state of
// singingID, and appends new or redline events atomically with expectedVersion
// optimistic concurrency control.
func ImportCSV(ctx context.Context, store *Store, singingID string, expectedVersion int64, actor string, r io.Reader) ([]Event, error) {
	if store == nil {
		return nil, fmt.Errorf("secretary: nil store")
	}
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	rows, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("secretary: read csv: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	existing, err := store.ListEvents(ctx, singingID)
	if err != nil {
		return nil, err
	}
	proj, err := Fold(existing)
	if err != nil {
		return nil, err
	}

	inputs, err := diffStringRowsToEvents(proj, rows, actor, "csv import")
	if err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return nil, nil
	}
	return store.AppendEvents(ctx, singingID, expectedVersion, inputs)
}
