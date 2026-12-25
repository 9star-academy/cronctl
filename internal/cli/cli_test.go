package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/9star-academy/cronctl/internal/notify"
	"github.com/9star-academy/cronctl/internal/runner"
	"github.com/9star-academy/cronctl/internal/store"
	"github.com/9star-academy/cronctl/internal/systemd"
)

type stubCommander struct{}

func (stubCommander) Run(_ context.Context, _ string, _ ...string) (string, error) {
	return "ActiveState=active\nNextElapseUSecRealtime=Sat 2026-12-26 03:00:00 CST\n", nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCLIEndToEndWorkflow(t *testing.T) {
	tmp := t.TempDir()
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewBufferString(`ok`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	st := store.New(filepath.Join(tmp, "etc"), filepath.Join(tmp, "hist"))
	sender := &notify.Sender{Client: client}
	mgr := &systemd.Manager{
		UnitDir:     filepath.Join(tmp, "units"),
		RenderOpts:  systemd.RenderOptions{BinaryPath: "/usr/local/bin/cronctl"},
		Cmd:         stubCommander{},
		SkipOSCheck: true,
	}

	runCLI := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		app := &App{
			Version: "v0.1.0-test",
			Stdout:  &out,
			Stderr:  &errBuf,
			Store:   st,
			Systemd: mgr,
			Sender:  sender,
			Runner:  runner.New(st, sender),
		}
		code := app.Run(context.Background(), args)
		return code, out.String(), errBuf.String()
	}

	// 1. Version
	code, out, _ := runCLI("--version")
	if code != 0 || !strings.Contains(out, "v0.1.0-test") {
		t.Fatalf("version failed: code=%d out=%q", code, out)
	}

	// 2. Configure and test notifier
	code, out, errOut := runCLI("notify", "set", "ops", "--type", "bark", "--url", "https://api.day.app/test/")
	if code != 0 {
		t.Fatalf("notify set failed: %d %s %s", code, out, errOut)
	}
	code, out, errOut = runCLI("notify", "test", "ops")
	if code != 0 || !strings.Contains(out, "测试通知已发送") {
		t.Fatalf("notify test failed: %d %s %s", code, out, errOut)
	}

	// 3. Dry-run add
	code, out, errOut = runCLI("add", "demo", "--every", "daily 03:00", "--cmd", "echo ok", "--dry-run")
	if code != 0 || !strings.Contains(out, "OnCalendar=*-*-* 03:00:00") {
		t.Fatalf("add dry-run failed: %d %s %s", code, out, errOut)
	}

	// 4. Real add + manual run + list + logs + pause + resume + rm
	code, out, errOut = runCLI("add", "demo", "--cron", "*/5 * * * *", "--cmd", "echo hello-world", "--notify", "ops")
	if code != 0 {
		t.Fatalf("add failed: %d %s %s", code, out, errOut)
	}

	code, out, errOut = runCLI("run", "demo")
	if code != 0 || !strings.Contains(out, "hello-world") {
		t.Fatalf("run failed: %d %s %s", code, out, errOut)
	}

	code, out, errOut = runCLI("list")
	if code != 0 || !strings.Contains(out, "demo") || !strings.Contains(out, "OK") {
		t.Fatalf("list failed: %d %s %s", code, out, errOut)
	}

	code, out, errOut = runCLI("logs", "demo", "--last", "3")
	if code != 0 || !strings.Contains(out, "hello-world") {
		t.Fatalf("logs failed: %d %s %s", code, out, errOut)
	}

	code, _, errOut = runCLI("pause", "demo")
	if code != 0 {
		t.Fatalf("pause failed: %d %s", code, errOut)
	}
	code, _, errOut = runCLI("resume", "demo")
	if code != 0 {
		t.Fatalf("resume failed: %d %s", code, errOut)
	}
	code, _, errOut = runCLI("rm", "demo", "--purge-logs")
	if code != 0 {
		t.Fatalf("rm failed: %d %s", code, errOut)
	}
}
