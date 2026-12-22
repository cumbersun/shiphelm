package providersetup

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

func OpenStore(path string) (*Store, error) {
	if err := privateDirectory(filepath.Dir(path)); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(path); err == nil && (!info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0) {
		return nil, setupError("invalid_store_path")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = f.Chmod(0600); err != nil {
		f.Close()
		return nil, err
	}
	f.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;
CREATE TABLE IF NOT EXISTS runtime_installations (id TEXT PRIMARY KEY,provider TEXT NOT NULL,binary_path TEXT NOT NULL,version TEXT NOT NULL,source TEXT NOT NULL,identity TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS provider_profiles (scope TEXT NOT NULL,provider TEXT NOT NULL,installation_id TEXT,auth_strategy TEXT NOT NULL,config_dir TEXT NOT NULL,revision INTEGER NOT NULL,authentication TEXT NOT NULL,error_code TEXT NOT NULL,PRIMARY KEY(scope,provider));
CREATE TABLE IF NOT EXISTS setup_jobs (id TEXT PRIMARY KEY,scope TEXT NOT NULL,provider TEXT NOT NULL,request_id TEXT NOT NULL,action TEXT NOT NULL,status TEXT NOT NULL,updated_at TEXT NOT NULL,data TEXT NOT NULL,UNIQUE(scope,provider,request_id));
CREATE UNIQUE INDEX IF NOT EXISTS one_active_setup ON setup_jobs(scope,provider) WHERE status IN ('running','waiting_user','cancelling');`)
	if err == nil {
		_, err = db.Exec(`CREATE TABLE IF NOT EXISTS setup_processes(scope TEXT NOT NULL,job TEXT NOT NULL,provider TEXT NOT NULL,data TEXT NOT NULL,PRIMARY KEY(scope,job));`)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}
func (s *Store) Close() error { return s.db.Close() }
func (s *Store) readProfile(scope, provider string) (profile, error) {
	p := profile{Authentication: Authentication{State: "unknown"}}
	var auth string
	err := s.db.QueryRow(`SELECT COALESCE(i.binary_path,''),COALESCE(i.version,''),COALESCE(i.source,''),COALESCE(i.identity,''),p.auth_strategy,p.config_dir,p.revision,p.authentication,p.error_code FROM provider_profiles p LEFT JOIN runtime_installations i ON i.id=p.installation_id WHERE p.scope=? AND p.provider=?`, scope, provider).Scan(&p.Runtime.BinaryPath, &p.Runtime.Version, &p.Runtime.Source, &p.Runtime.Identity, &p.Runtime.AuthStrategy, &p.Runtime.ConfigDir, &p.Revision, &auth, &p.ErrorCode)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	err = json.Unmarshal([]byte(auth), &p.Authentication)
	return p, err
}
func (s *Store) saveProfile(scope, provider string, p profile) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var installationID any
	if p.Runtime.BinaryPath != "" {
		sum := sha256.Sum256([]byte(provider + "\x00" + p.Runtime.BinaryPath + "\x00" + p.Runtime.Version + "\x00" + p.Runtime.Identity))
		installationID = hex.EncodeToString(sum[:])
		if _, err = tx.Exec(`INSERT OR IGNORE INTO runtime_installations VALUES(?,?,?,?,?,?)`, installationID, provider, p.Runtime.BinaryPath, p.Runtime.Version, p.Runtime.Source, p.Runtime.Identity); err != nil {
			return err
		}
	}
	auth, err := json.Marshal(p.Authentication)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO provider_profiles VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(scope,provider) DO UPDATE SET installation_id=excluded.installation_id,auth_strategy=excluded.auth_strategy,config_dir=excluded.config_dir,revision=excluded.revision,authentication=excluded.authentication,error_code=excluded.error_code`, scope, provider, installationID, p.Runtime.AuthStrategy, p.Runtime.ConfigDir, p.Revision, string(auth), p.ErrorCode)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func jobData(j Job) (string, error) {
	j.Authorization = nil
	data, err := json.Marshal(j)
	return string(data), err
}
func (s *Store) CreateJob(scope string, j Job) error {
	data, err := jobData(j)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cutoff := time.Now().UTC().Add(-7 * 24 * time.Hour).Format(time.RFC3339Nano)
	if _, err = tx.Exec(`DELETE FROM setup_jobs WHERE status IN ('succeeded','failed','cancelled','interrupted') AND updated_at<?`, cutoff); err != nil {
		return err
	}
	var count int
	if err = tx.QueryRow(`SELECT count(*) FROM setup_jobs`).Scan(&count); err != nil {
		return err
	}
	if count >= 1000 {
		return setupError("job_capacity_reached")
	}
	_, err = tx.Exec(`INSERT INTO setup_jobs VALUES(?,?,?,?,?,?,?,?)`, j.ID, scope, j.Provider, j.RequestID, j.Action, j.Status, j.UpdatedAt.Format(time.RFC3339Nano), data)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) saveJob(scope string, j Job) error {
	data, err := jobData(j)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE setup_jobs SET status=?,updated_at=?,data=? WHERE id=? AND scope=? AND status IN ('running','waiting_user','cancelling')`, j.Status, j.UpdatedAt.Format(time.RFC3339Nano), data, j.ID, scope)
	return err
}
func decodeJob(row *sql.Row) (Job, error) {
	var data string
	var j Job
	err := row.Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return j, setupError("job_not_found")
	}
	if err != nil {
		return j, err
	}
	err = json.Unmarshal([]byte(data), &j)
	return j, err
}
func (s *Store) job(scope, id string) (Job, error) {
	return decodeJob(s.db.QueryRow(`SELECT data FROM setup_jobs WHERE scope=? AND id=?`, scope, id))
}
func (s *Store) request(scope, provider, request string) (Job, error) {
	return decodeJob(s.db.QueryRow(`SELECT data FROM setup_jobs WHERE scope=? AND provider=? AND request_id=?`, scope, provider, request))
}
func (s *Store) active(scope, provider string) (Job, error) {
	return decodeJob(s.db.QueryRow(`SELECT data FROM setup_jobs WHERE scope=? AND provider=? AND status IN ('running','waiting_user','cancelling')`, scope, provider))
}
func (s *Store) latest(scope, provider string) (Job, error) {
	return decodeJob(s.db.QueryRow(`SELECT data FROM setup_jobs WHERE scope=? AND provider=? ORDER BY updated_at DESC LIMIT 1`, scope, provider))
}
func (s *Store) recover(scope string) error {
	rows, err := s.db.Query(`SELECT data FROM setup_jobs WHERE scope=? AND status IN ('running','waiting_user','cancelling')`, scope)
	if err != nil {
		return err
	}
	var jobs []Job
	for rows.Next() {
		var data string
		var j Job
		if err = rows.Scan(&data); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal([]byte(data), &j); err != nil {
			rows.Close()
			return err
		}
		jobs = append(jobs, j)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, j := range jobs {
		p, profileErr := s.readProfile(scope, j.Provider)
		if profileErr != nil {
			return profileErr
		}
		p.Authentication.State = "unknown"
		p.ErrorCode = "gateway_restarted"
		p.Revision++
		if profileErr = s.saveProfile(scope, j.Provider, p); profileErr != nil {
			return profileErr
		}
		j.Status = "interrupted"
		j.ErrorCode = "gateway_restarted"
		j.Revision++
		j.UpdatedAt = time.Now().UTC()
		if err = s.saveJob(scope, j); err != nil {
			return err
		}
	}
	return nil
}
