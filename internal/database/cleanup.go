package database

import (
	"database/sql"
	"errors"
	"fmt"
)

func rollback(tx *sql.Tx, err *error) {
	rbErr := tx.Rollback()
	if rbErr == nil || errors.Is(rbErr, sql.ErrTxDone) {
		return
	}
	*err = errors.Join(*err, fmt.Errorf("rolling back transaction: %w", rbErr))
}

func closeRows(rows *sql.Rows, err *error) {
	if closeErr := rows.Close(); closeErr != nil {
		*err = errors.Join(*err, fmt.Errorf("closing rows: %w", closeErr))
	}
}

func commit(tx *sql.Tx) error {
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing transaction: %w", err)
	}
	return nil
}
