package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/9star-academy/cronctl/internal/store"
	"github.com/9star-academy/cronctl/internal/systemd"
)

func TestImportCrontabDryRunAndApply(t *testing.T) {
	tmp := t.TempDir()
	crontabPath := filepath.Join(tmp, "crontab.txt")
	content := strings.Join([]string{
		"# comment line",
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"*/5 * * * * /usr/local/bin/health.sh --quiet",
		"@daily /usr/local/bin/bakctl run pg-prod",
		"0 4 * * 1 bash /opt/scripts/cleanup.sh",
	}, "\n") + "\n"
	if err := os.WriteFile(crontabPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	st := store.New(filepath.Join(tmp, "etc"), filepath.Join(tmp, "hist"))
	mgr := &systemd.Manager{
		UnitDir:     filepath.Join(tmp, "units"),
		RenderOpts:  systemd.RenderOptions{BinaryPath: "/usr/local/bin/cronctl"},
		Cmd:         stubCommander{},
		SkipOSCheck: true,
	}

	var out, errBuf bytes.Buffer
	app := &App{Version: "test", Stdout: &out, Stderr: &errBuf, Store: st, Systemd: mgr}
	if code := app.Run(context.Background(), []string{"import-crontab", "--file", crontabPath, "--dry-run"}); code != 0 {
		t.Fatalf("dry-run failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "发现 3 条可导入任务") {
		t.Fatalf("unexpected dry-run output: %s", out.String())
	}

	out.Reset()
	if code := app.Run(context.Background(), []string{"import-crontab", "--file", crontabPath}); code != 0 {
		t.Fatalf("import failed: code=%d err=%s", code, errBuf.String())
	}
	jobs, err := st.ListJobs()
	if err != nil || len(jobs) != 3 {
		t.Fatalf("expected 3 imported jobs, got %d (err=%v)", len(jobs), err)
	}
}
