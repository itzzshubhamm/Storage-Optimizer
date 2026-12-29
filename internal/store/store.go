package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

const (
	appDirName = "StoragePilot"
	dbFileName = "storagepilot.db"
)

// Options configures a SQLite Store.
type Options struct {
	Path          string
	BatchSize     int
	ChannelBuffer int
	MaxReadConns  int
}

// Store manages the local SQLite storage index using separate serialized write
// and concurrent read pools (WAL mode).
type Store struct {
	path          string
	writeDB       *sql.DB
	readDB        *sql.DB
	batchSize     int
	channelBuffer int

	mu     sync.RWMutex
	closed bool
}

// DefaultDBPath returns the OS-specific user data path for the StoragePilot database.
// It creates the parent directory if it does not already exist.
func DefaultDBPath() (string, error) {
	baseDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	dir := filepath.Join(baseDir, appDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create app data dir %q: %w", dir, err)
	}
	return filepath.Join(dir, dbFileName), nil
}

// Open initializes (or opens) the SQLite database, applies PRAGMAs, and runs pending migrations.
func Open(ctx context.Context, opts Options) (*Store, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	dbPath := strings.TrimSpace(opts.Path)
	if dbPath == "" {
		var err error
		dbPath, err = DefaultDBPath()
		if err != nil {
			return nil, err
		}
	} else if dbPath != ":memory:" {
		absPath, err := filepath.Abs(dbPath)
		if err != nil {
			return nil, fmt.Errorf("resolve db path: %w", err)
		}
		dbPath = absPath
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
			return nil, fmt.Errorf("create db parent dir: %w", err)
		}
	}

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = DefaultBatchSize
	}
	channelBuffer := opts.ChannelBuffer
	if channelBuffer <= 0 {
		channelBuffer = DefaultChannelBuffer
	}
	maxReadConns := opts.MaxReadConns
	if maxReadConns <= 0 {
		maxReadConns = 4
	}

	dsn := buildDSN(dbPath, false)
	writeDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite writer: %w", err)
	}
	// Single connection serializes all writes inside Go to avoid SQLITE_BUSY contention.
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)

	if err := configureWriter(ctx, writeDB, dbPath == ":memory:"); err != nil {
		_ = writeDB.Close()
		return nil, err
	}

	if err := runMigrations(ctx, writeDB); err != nil {
		_ = writeDB.Close()
		return nil, err
	}

	readDB := writeDB
	if dbPath != ":memory:" {
		readDSN := buildDSN(dbPath, true)
		rdb, err := sql.Open("sqlite", readDSN)
		if err != nil {
			_ = writeDB.Close()
			return nil, fmt.Errorf("open sqlite reader: %w", err)
		}
		rdb.SetMaxOpenConns(maxReadConns)
		rdb.SetMaxIdleConns(maxReadConns)
		if err := rdb.PingContext(ctx); err != nil {
			_ = rdb.Close()
			_ = writeDB.Close()
			return nil, fmt.Errorf("ping sqlite reader: %w", err)
		}
		readDB = rdb
	}

	return &Store{
		path:          dbPath,
		writeDB:       writeDB,
		readDB:        readDB,
		batchSize:     batchSize,
		channelBuffer: channelBuffer,
	}, nil
}

func buildDSN(dbPath string, readOnly bool) string {
	if dbPath == ":memory:" {
		return ":memory:?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	}

	slash := filepath.ToSlash(dbPath)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}

	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "temp_store(MEMORY)")
	q.Add("_pragma", "cache_size(-65536)")
	if readOnly {
		q.Set("mode", "ro")
	} else {
		q.Add("_pragma", "journal_mode(WAL)")
		q.Add("_pragma", "synchronous(NORMAL)")
	}

	u := url.URL{
		Scheme:   "file",
		Path:     slash,
		RawQuery: q.Encode(),
	}
	return u.String()
}

func configureWriter(ctx context.Context, db *sql.DB, isMemory bool) error {
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping sqlite writer: %w", err)
	}
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("enable foreign_keys: %w", err)
	}
	if _, err := db.ExecContext(ctx, `PRAGMA busy_timeout = 5000`); err != nil {
		return fmt.Errorf("set busy_timeout: %w", err)
	}
	if !isMemory {
		var mode string
		if err := db.QueryRowContext(ctx, `PRAGMA journal_mode = WAL`).Scan(&mode); err != nil {
			return fmt.Errorf("enable WAL mode: %w", err)
		}
		if _, err := db.ExecContext(ctx, `PRAGMA synchronous = NORMAL`); err != nil {
			return fmt.Errorf("set synchronous=NORMAL: %w", err)
		}
	}
	return nil
}

// Path returns the filesystem path of the opened SQLite database.
func (s *Store) Path() string {
	return s.path
}

// Close closes both read and write SQLite pools cleanly. It is safe to call repeatedly.
func (s *Store) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	readDB := s.readDB
	writeDB := s.writeDB
	s.mu.Unlock()

	var errs []error
	if readDB != nil && readDB != writeDB {
		if err := readDB.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close sqlite reader: %w", err))
		}
	}
	if writeDB != nil {
		if err := writeDB.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close sqlite writer: %w", err))
		}
	}
	return errors.Join(errs...)
}

func (s *Store) checkOpen() error {
	s.mu.RLock()
	closed := s.closed
	s.mu.RUnlock()
	if closed {
		return ErrStoreClosed
	}
	return nil
}

// WithTx executes fn inside a write transaction, rolling back on error.
func (s *Store) WithTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	if err := s.checkOpen(); err != nil {
		return err
	}
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}
