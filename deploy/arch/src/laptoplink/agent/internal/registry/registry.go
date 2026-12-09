// Package registry stores paired devices in SQLite.
package registry

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

var ErrNotFound = errors.New("device not found")

type Device struct {
	ID             string
	Name           string
	CertSerial     string
	ApprovalPubKey []byte
	Permissions    []string
	CreatedAt      time.Time
	LastSeenAt     time.Time // zero when never seen
	RevokedAt      time.Time // zero while active
}

func (d Device) Revoked() bool { return !d.RevokedAt.IsZero() }

func (d Device) Has(perm string) bool {
	for _, p := range d.Permissions {
		if p == perm {
			return true
		}
	}
	return false
}

type Registry struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS devices (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  cert_serial TEXT NOT NULL UNIQUE,
  approval_pubkey BLOB NOT NULL,
  permissions TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  last_seen_at INTEGER,
  revoked_at INTEGER
);
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
`

// Open opens (and creates) the registry file. Use ":memory:" in tests.
func Open(path string) (*Registry, error) {
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	if path == ":memory:" {
		dsn = "file::memory:"
	}
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &Registry{db: db}, nil
}

func (r *Registry) Close() error { return r.db.Close() }

func (r *Registry) Add(d Device) error {
	_, err := r.db.Exec(`INSERT INTO devices (id,name,cert_serial,approval_pubkey,permissions,created_at) VALUES (?,?,?,?,?,?)`,
		d.ID, d.Name, d.CertSerial, d.ApprovalPubKey, strings.Join(d.Permissions, ","), d.CreatedAt.Unix())
	return err
}

const cols = `id,name,cert_serial,approval_pubkey,permissions,created_at,last_seen_at,revoked_at`

func scan(row interface{ Scan(...any) error }) (Device, error) {
	var d Device
	var perms string
	var created int64
	var seen, revoked sql.NullInt64
	if err := row.Scan(&d.ID, &d.Name, &d.CertSerial, &d.ApprovalPubKey, &perms, &created, &seen, &revoked); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return d, ErrNotFound
		}
		return d, err
	}
	d.CreatedAt = time.Unix(created, 0)
	if perms != "" {
		d.Permissions = strings.Split(perms, ",")
	}
	if seen.Valid {
		d.LastSeenAt = time.Unix(seen.Int64, 0)
	}
	if revoked.Valid {
		d.RevokedAt = time.Unix(revoked.Int64, 0)
	}
	return d, nil
}

func (r *Registry) GetBySerial(serial string) (Device, error) {
	return scan(r.db.QueryRow(`SELECT `+cols+` FROM devices WHERE cert_serial=?`, serial))
}

func (r *Registry) Get(id string) (Device, error) {
	return scan(r.db.QueryRow(`SELECT `+cols+` FROM devices WHERE id=?`, id))
}

func (r *Registry) List() ([]Device, error) {
	rows, err := r.db.Query(`SELECT ` + cols + ` FROM devices ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		d, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Revoke marks a device revoked. Revoking twice keeps the first timestamp.
func (r *Registry) Revoke(id string) error {
	res, err := r.db.Exec(`UPDATE devices SET revoked_at=COALESCE(revoked_at,?) WHERE id=?`, time.Now().Unix(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Registry) SetPermissions(id string, perms []string) error {
	res, err := r.db.Exec(`UPDATE devices SET permissions=? WHERE id=?`, strings.Join(perms, ","), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Registry) Touch(id string) error {
	_, err := r.db.Exec(`UPDATE devices SET last_seen_at=? WHERE id=?`, time.Now().Unix(), id)
	return err
}

func (r *Registry) Setting(key string) (string, bool) {
	var v string
	if err := r.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v); err != nil {
		return "", false
	}
	return v, true
}

func (r *Registry) SetSetting(key, value string) error {
	_, err := r.db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}
