package providersetup

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Identity contains no command arguments: authorization codes can appear there.
type processIdentity struct {
	PID      int    `json:"pid"`
	PGID     int    `json:"pgid"`
	Started  string `json:"started"`
	Identity string `json:"executable_identity"`
}
type processJournal struct {
	store                *Store
	scope, job, provider string
}
type processJournalKey struct{}

func inspectProcess(ctx context.Context, pid int) (processIdentity, error) {
	pgid, err := syscall.Getpgid(pid)
	if err != nil {
		return processIdentity{}, err
	}
	comm, err := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
	if err != nil {
		return processIdentity{}, err
	}
	path := strings.TrimSpace(string(comm))
	if !filepath.IsAbs(path) {
		return processIdentity{}, setupError("process_identity_unavailable")
	}
	identity, err := binaryIdentity(path)
	if err != nil {
		return processIdentity{}, err
	}
	started, err := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(pid), "-o", "lstart=").Output()
	if err != nil || len(strings.TrimSpace(string(started))) == 0 {
		return processIdentity{}, setupError("process_identity_unavailable")
	}
	return processIdentity{PID: pid, PGID: pgid, Started: strings.TrimSpace(string(started)), Identity: identity}, nil
}

func (s *Store) recordProcess(scope, job, provider string, identity processIdentity) error {
	data, err := json.Marshal(identity)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO setup_processes(scope,job,provider,data) VALUES(?,?,?,?) ON CONFLICT(scope,job) DO UPDATE SET data=excluded.data`, scope, job, provider, string(data))
	return err
}
func (s *Store) clearProcess(scope, job string) error {
	_, err := s.db.Exec(`DELETE FROM setup_processes WHERE scope=? AND job=?`, scope, job)
	return err
}
func (s *Store) recoverProcesses(scope string) (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT job,provider,data FROM setup_processes WHERE scope=?`, scope)
	if err != nil {
		return nil, err
	}
	type pending struct {
		job, provider string
		identity      processIdentity
	}
	var list []pending
	for rows.Next() {
		var p pending
		var data string
		if err = rows.Scan(&p.job, &p.provider, &data); err != nil {
			rows.Close()
			return nil, err
		}
		if err = json.Unmarshal([]byte(data), &p.identity); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, p)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	blocked := map[string]bool{}
	for _, p := range list {
		old := p.identity
		if old.PID <= 0 || old.PGID != old.PID {
			blocked[p.provider] = true
			continue
		}
		if errors.Is(syscall.Kill(old.PID, 0), syscall.ESRCH) && errors.Is(syscall.Kill(-old.PGID, 0), syscall.ESRCH) {
			if err = s.clearProcess(scope, p.job); err != nil {
				return nil, err
			}
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		current, inspectErr := inspectProcess(ctx, old.PID)
		cancel()
		if inspectErr != nil || current != old {
			blocked[p.provider] = true
			continue
		}
		// Signal only the group whose leader, start time and binary still match.
		if err = syscall.Kill(-old.PGID, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			blocked[p.provider] = true
			continue
		}
		if err = s.clearProcess(scope, p.job); err != nil {
			return nil, err
		}
	}
	return blocked, nil
}
