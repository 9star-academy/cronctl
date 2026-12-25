package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/9star-academy/cronctl/internal/model"
)

func TestStoreJobsNotifiersAndHistory(t *testing.T) {
	tmp := t.TempDir()
	st := New(filepath.Join(tmp, "etc"), filepath.Join(tmp, "history"))

	// Jobs
	job := model.Job{
		Name:        "db-backup",
		ScheduleRaw: "every daily 03:00",
		OnCalendar:  "*-*-* 03:00:00",
		Command:     "echo ok",
		TimeoutSec:  60,
		NotifyOn:    model.NotifyOnFail,
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
	}
	if err := st.SaveJob(job); err != nil {
		t.Fatalf("SaveJob: %v", err)
	}

	got, err := st.GetJob("db-backup")
	if err != nil || got.Command != "echo ok" {
		t.Fatalf("GetJob: got=%+v err=%v", got, err)
	}

	jobs, err := st.ListJobs()
	if err != nil || len(jobs) != 1 {
		t.Fatalf("ListJobs: len=%d err=%v", len(jobs), err)
	}

	// Notifiers (check 0600 permissions)
	ch := model.Notifier{
		Name: "ops",
		Type: model.NotifierBark,
		URL:  "https://api.day.app/secret/",
	}
	if err := st.SaveNotifier(ch); err != nil {
		t.Fatalf("SaveNotifier: %v", err)
	}
	info, err := os.Stat(st.notifiersPath())
	if err != nil {
		t.Fatalf("Stat notifiers: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("notifiers.json perm = %o, want 0600", perm)
	}

	// History & ConsecutiveFailures
	for i := 0; i < 4; i++ {
		code := 0
		if i >= 2 {
			code = 1
		}
		if err := st.AppendHistory(model.RunRecord{
			RunID:    "r",
			JobName:  "db-backup",
			ExitCode: code,
		}); err != nil {
			t.Fatalf("AppendHistory: %v", err)
		}
	}
	recs, err := st.ReadHistory("db-backup", 10)
	if err != nil || len(recs) != 4 {
		t.Fatalf("ReadHistory: len=%d err=%v", len(recs), err)
	}
	if fails := ConsecutiveFailures(recs); fails != 2 {
		t.Fatalf("ConsecutiveFailures = %d, want 2", fails)
	}

	if err := st.DeleteJob("db-backup"); err != nil {
		t.Fatalf("DeleteJob: %v", err)
	}
	if err := st.DeleteHistory("db-backup"); err != nil {
		t.Fatalf("DeleteHistory: %v", err)
	}
}
