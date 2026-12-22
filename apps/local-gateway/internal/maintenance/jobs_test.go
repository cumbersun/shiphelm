package maintenance

import (
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDurableJobCancelAndStopBoundary(t *testing.T) {
	dir := t.TempDir()
	job := Job{ID: "one", Action: "update", Status: "running", Stage: "waiting", StartedAt: time.Now()}
	if e := Save(dir, job); e != nil {
		t.Fatal(e)
	}
	read := Load(dir)
	if read == nil || read.ID != job.ID {
		t.Fatal("job not recovered")
	}
	if e := Cancel(dir); e != nil {
		t.Fatal(e)
	}
	if BeginStop(dir, &job) == nil {
		t.Fatal("stopped cancelled job")
	}
	os.Remove(filepath.Join(dir, "maintenance.cancel"))
	if e := BeginStop(dir, &job); e != nil {
		t.Fatal(e)
	}
	if Cancel(dir) == nil {
		t.Fatal("cancelled after stop began")
	}
	info, _ := os.Stat(filepath.Join(dir, "maintenance.json"))
	if info.Mode().Perm() != 0600 {
		t.Fatal("job file permissions")
	}
}

func TestRecoverInterruptedWorkerOnlyReleasesOwnInstallLock(t *testing.T) {
	for _, owner := range []string{"one", "other"} {
		t.Run(owner, func(t *testing.T) {
			dir := t.TempDir()
			job := Job{ID: "one", Action: "update", Status: "running", Stage: "waiting", StartedAt: time.Now().Add(-time.Minute)}
			if err := Save(dir, job); err != nil {
				t.Fatal(err)
			}
			lock := filepath.Join(dir, "install.lock")
			os.Mkdir(lock, 0700)
			os.WriteFile(filepath.Join(lock, "maintenance-owner"), []byte(owner), 0600)
			work := filepath.Join(dir, job.ID)
			os.Mkdir(work, 0700)
			os.WriteFile(filepath.Join(work, "request.json"), []byte("private"), 0600)
			recovered := Inspect(dir)
			if recovered.Status != "failed" {
				t.Fatalf("stuck job: %+v", recovered)
			}
			_, err := os.Stat(lock)
			if owner == "one" && !os.IsNotExist(err) {
				t.Fatal("own abandoned lock retained")
			}
			if owner == "other" && err != nil {
				t.Fatal("removed another installer lock")
			}
			if _, err := os.Stat(filepath.Join(work, "request.json")); !os.IsNotExist(err) {
				t.Fatal("retained expired binding credential")
			}
		})
	}
}

func TestInspectDoesNotInterruptLiveWorker(t *testing.T) {
	dir := t.TempDir()
	Save(dir, Job{ID: "one", Status: "running", StartedAt: time.Now().Add(-time.Minute)})
	unlock, err := lifecycle.Lock(dir, "maintenance-worker.lock")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if job := Inspect(dir); job.Status != "running" {
		t.Fatalf("interrupted live worker: %+v", job)
	}
}

func TestLaunchFailureErasesPendingBindingCredential(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := Dir()
	os.MkdirAll(filepath.Join(dir, "maintenance.log"), 0700)
	if _, err := Start(Request{Action: "bind", Token: "private-fixture"}); err == nil {
		t.Fatal("expected log-open failure")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "maintenance-*", "request.json"))
	if len(files) != 0 {
		t.Fatal("failed launch retained binding credential")
	}
	if job := Load(dir); job == nil || job.Status != "failed" {
		t.Fatalf("failed launch reported running: %+v", job)
	}
}
