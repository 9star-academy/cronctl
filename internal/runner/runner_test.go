package runner

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/9star-academy/cronctl/internal/model"
	"github.com/9star-academy/cronctl/internal/notify"
	"github.com/9star-academy/cronctl/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRunnerSuccessFailureTimeoutAndNotify(t *testing.T) {
	tmp := t.TempDir()
	st := store.New(filepath.Join(tmp, "etc"), filepath.Join(tmp, "hist"))

	var notified atomic.Int32
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			notified.Add(1)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewBufferString(`ok`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	if err := st.SaveNotifier(model.Notifier{
		Name: "hook",
		Type: model.NotifierWebhook,
		URL:  "https://example.com/hook",
	}); err != nil {
		t.Fatalf("SaveNotifier: %v", err)
	}

	r := New(st, &notify.Sender{Client: client})

	// 1. Success run with NotifyOnFail -> should NOT notify
	var live bytes.Buffer
	rec, err := r.Execute(context.Background(), model.Job{
		Name:       "hello",
		Command:    "echo hi-cronctl",
		TimeoutSec: 10,
		Notify:     []string{"hook"},
		NotifyOn:   model.NotifyOnFail,
	}, Options{Manual: true, SendNotify: true, StreamOutput: &live})
	if err != nil {
		t.Fatalf("Execute success: %v", err)
	}
	if !rec.Success() || !strings.Contains(rec.OutputTail, "hi-cronctl") || !strings.Contains(live.String(), "hi-cronctl") {
		t.Fatalf("unexpected success record: %+v live=%q", rec, live.String())
	}
	if notified.Load() != 0 {
		t.Fatalf("expected 0 notifications on success, got %d", notified.Load())
	}

	// 2. Failing run -> SHOULD notify
	rec, err = r.Execute(context.Background(), model.Job{
		Name:       "boom",
		Command:    "echo err-detail >&2; exit 42",
		TimeoutSec: 10,
		Notify:     []string{"hook"},
		NotifyOn:   model.NotifyOnFail,
	}, Options{SendNotify: true})
	if err != nil {
		t.Fatalf("Execute fail: %v", err)
	}
	if rec.ExitCode != 42 || rec.NotifyStatus != "sent" || notified.Load() != 1 {
		t.Fatalf("unexpected failure record: %+v notified=%d", rec, notified.Load())
	}

	// 3. Timeout run -> timed_out=true, exit_code=124, SHOULD notify
	rec, err = r.Execute(context.Background(), model.Job{
		Name:       "slow",
		Command:    "sleep 5",
		TimeoutSec: 1,
		Notify:     []string{"hook"},
		NotifyOn:   model.NotifyOnFail,
	}, Options{SendNotify: true})
	if err != nil {
		t.Fatalf("Execute timeout: %v", err)
	}
	if !rec.TimedOut || rec.ExitCode != 124 || notified.Load() != 2 {
		t.Fatalf("unexpected timeout record: %+v notified=%d", rec, notified.Load())
	}

	// 4. Recovery run on previously failing job "boom" -> SHOULD send recovery alert
	rec, err = r.Execute(context.Background(), model.Job{
		Name:       "boom",
		Command:    "echo back-online",
		TimeoutSec: 10,
		Notify:     []string{"hook"},
		NotifyOn:   model.NotifyOnFail,
	}, Options{SendNotify: true})
	if err != nil {
		t.Fatalf("Execute recovery: %v", err)
	}
	if !rec.Success() || !rec.Recovered || rec.NotifyStatus != "sent" || notified.Load() != 3 {
		t.Fatalf("expected recovery notification: %+v notified=%d", rec, notified.Load())
	}

	// 5. Retry on failure -> Attempts should be 2
	rec, err = r.Execute(context.Background(), model.Job{
		Name:          "flaky",
		Command:       "exit 7",
		TimeoutSec:    10,
		Retry:         1,
		RetryDelaySec: 1,
	}, Options{})
	if err != nil {
		t.Fatalf("Execute retry: %v", err)
	}
	if rec.Attempts != 2 || rec.ExitCode != 7 {
		t.Fatalf("expected 2 attempts with exit 7, got %+v", rec)
	}

	// 6. Overlapping lock rejection
	unlock, err := st.TryLockJob("locked-job")
	if err != nil {
		t.Fatalf("TryLockJob: %v", err)
	}
	defer unlock()
	if _, err := r.Execute(context.Background(), model.Job{
		Name:       "locked-job",
		Command:    "echo should-not-run",
		TimeoutSec: 5,
	}, Options{}); err == nil {
		t.Fatalf("expected concurrent execution to be rejected by lock")
	}
}
