package systemd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/9star-academy/cronctl/internal/model"
)

type fakeCommander struct {
	calls [][]string
	out   string
}

func (f *fakeCommander) Run(_ context.Context, name string, args ...string) (string, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	return f.out, nil
}

func TestManagerInstallPauseResumeRemove(t *testing.T) {
	unitDir := t.TempDir()
	cmd := &fakeCommander{
		out: "ActiveState=active\nNextElapseUSecRealtime=Sat 2026-12-26 03:00:00 CST\n",
	}
	mgr := &Manager{
		UnitDir:     unitDir,
		RenderOpts:  RenderOptions{BinaryPath: "/usr/local/bin/cronctl"},
		Cmd:         cmd,
		SkipOSCheck: true,
	}

	job := model.Job{
		Name:        "db-backup",
		Description: "Nightly backup",
		ScheduleRaw: "every daily 03:00",
		OnCalendar:  "*-*-* 03:00:00",
		JitterSec:   30,
		Persistent:  true,
	}

	ctx := context.Background()
	if err := mgr.Install(ctx, job); err != nil {
		t.Fatalf("Install: %v", err)
	}

	svcBytes, err := os.ReadFile(filepath.Join(unitDir, "cronctl-db-backup.service"))
	if err != nil {
		t.Fatalf("read service: %v", err)
	}
	if !strings.Contains(string(svcBytes), "ExecStart=/usr/local/bin/cronctl _run db-backup") {
		t.Fatalf("unexpected service content:\n%s", string(svcBytes))
	}

	timerBytes, err := os.ReadFile(filepath.Join(unitDir, "cronctl-db-backup.timer"))
	if err != nil {
		t.Fatalf("read timer: %v", err)
	}
	if !strings.Contains(string(timerBytes), "OnCalendar=*-*-* 03:00:00") ||
		!strings.Contains(string(timerBytes), "RandomizedDelaySec=30s") {
		t.Fatalf("unexpected timer content:\n%s", string(timerBytes))
	}

	info := mgr.QueryTimer(ctx, job)
	if info.ActiveState != "active" || !strings.Contains(info.NextTrigger, "03:00:00") {
		t.Fatalf("unexpected timer info: %+v", info)
	}

	if err := mgr.Pause(ctx, job); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if err := mgr.Resume(ctx, job); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if err := mgr.Remove(ctx, job); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(filepath.Join(unitDir, "cronctl-db-backup.timer")); !os.IsNotExist(err) {
		t.Fatalf("expected timer file to be removed")
	}
}
