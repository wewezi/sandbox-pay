package db

import (
	"context"
	"database/sql"
)

// ReadSnapshot 使用独立只读连接固定 WAL 快照，长时间导出不占用主连接。
func (s *Store) ReadSnapshot(ctx context.Context, fn func(*TxScope) error) error {
	reader := s.db
	if s.path != "" && s.path != ":memory:" {
		uri, err := sqliteFileURI(s.path)
		if err != nil {
			return err
		}
		reader, err = sql.Open("sqlite", uri+"?mode=ro&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
		if err != nil {
			return err
		}
		reader.SetMaxOpenConns(1)
		defer reader.Close()
	}
	tx, err := reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(transactionScope(tx)); err != nil {
		return err
	}
	return tx.Commit()
}
