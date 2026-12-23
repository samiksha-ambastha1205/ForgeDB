package forgedb

import (
	"errors"

	"forgedb/internal/lsmstore"
	"forgedb/internal/mvcc"
	"forgedb/internal/relational"
	"forgedb/internal/sql/parser"
)

// Session owns the transaction state for one SQL client. Sessions share the
// database and may have overlapping snapshots.
type Session struct {
	db     *DB
	tx     *mvcc.Tx
	rel    *relational.Database
	closed bool
}

func (db *DB) NewSession() *Session {
	db.mu.Lock()
	defer db.mu.Unlock()
	s := &Session{db: db, closed: db.closed}
	if !db.closed {
		db.sessions[s] = true
	}
	return s
}

// Exec supports BEGIN, COMMIT and ROLLBACK in addition to ordinary SQL.
func (s *Session) Exec(sql string) (Result, error) {
	stmt, err := parser.Parse(sql)
	if err != nil {
		return Result{}, err
	}
	db := s.db
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed || s.closed {
		return Result{}, errors.New("session is closed")
	}
	switch stmt.Kind {
	case "BEGIN":
		if s.tx != nil {
			return Result{}, errors.New("transaction already active")
		}
		s.tx = db.versions.Begin()
		s.rel = relational.Open(&lsmstore.Store{Tx: s.tx})
		return Result{}, nil
	case "COMMIT", "ROLLBACK":
		if s.tx == nil {
			return Result{}, errors.New("no active transaction")
		}
		if stmt.Kind == "COMMIT" {
			err = s.tx.Commit()
		} else {
			err = s.tx.Rollback()
		}
		s.tx, s.rel = nil, nil
		return Result{}, err
	default:
		if s.tx != nil {
			return db.executeLocked(s.rel, stmt)
		}
		return db.executeLocked(db.rel, stmt)
	}
}

func (s *Session) Close() error {
	db := s.db
	db.mu.Lock()
	defer db.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	delete(db.sessions, s)
	if s.tx != nil {
		err := s.tx.Rollback()
		s.tx, s.rel = nil, nil
		return err
	}
	return nil
}
