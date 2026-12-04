package sqlite

import (
	"database/sql"
	"fmt"
	"strconv"
)

// nextProjectNumericID returns the next numeric ID in the project.
// Each project counts from 1, so TM/#1 and BILL/#1 can both exist.
// The GLOB filter skips IDs that are not all digits, such as ULIDs.
// Call it in the same transaction as the insert, so the read and write stay atomic.
func nextProjectNumericID(tx *sql.Tx, project string) (string, error) {
	const q = `
		SELECT COALESCE(MAX(CAST(id AS INTEGER)), 0) FROM tasks
		WHERE project_id = ?
		  AND id GLOB '[0-9]*' AND id NOT GLOB '*[^0-9]*'`
	var max int64
	if err := tx.QueryRow(q, project).Scan(&max); err != nil {
		return "", fmt.Errorf("query next id for project %q: %w", project, err)
	}
	return strconv.FormatInt(max+1, 10), nil
}
