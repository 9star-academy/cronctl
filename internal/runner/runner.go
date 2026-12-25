package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/9star-academy/cronctl/internal/model"
	"github.com/9star-academy/cronctl/internal/notify"
	"github.com/9star-academy/cronctl/internal/store"
)

const MaxOutputTailBytes = 4096

// Options configures a single job execution.
type Options struct {
	Manual       bool
	SendNotify   bool
	StreamOutput io.Writer // When non-nil, streams stdout/stderr live (used by `cronctl run`).
	Now          func() time.Time
}

// Runner executes jobs, records history, and dispatches failure/status alerts.
type Runner struct {
	Store  *store.Store
	Sender *notify.Sender
}

// New creates a Runner.
func New(st *store.Store, sender *notify.Sender) *Runner {
	if sender == nil {
		sender = notify.NewSender()
	}
	return &Runner{
		Store:  st,
		Sender: sender,
	}
}

// Execute runs the given job command, persists the RunRecord, and sends notifications if configured.
func (r *Runner) Execute(ctx context.Context, job model.Job, opts Options) (model.RunRecord, error) {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	startedAt := nowFn()
	runCtx := ctx
	var cancel context.CancelFunc
	if job.TimeoutSec > 0 {
		runCtx, cancel = context.WithTimeout(ctx, time.Duration(job.TimeoutSec)*time.Second)
		defer cancel()
	}

	cmd := exec.CommandContext(runCtx, "/bin/sh", "-c", job.Command)
	if job.WorkDir != "" {
		cmd.Dir = job.WorkDir
	}
	cmd.Env = buildEnv(job.Env)

	if job.User != "" {
		if err := applyUserCredential(cmd, job.User); err != nil {
			return model.RunRecord{}, err
		}
	}

	tailBuf := newTailBuffer(MaxOutputTailBytes)
	var outWriter io.Writer = tailBuf
	if opts.StreamOutput != nil {
		outWriter = io.MultiWriter(opts.StreamOutput, tailBuf)
	}
	cmd.Stdout = outWriter
	cmd.Stderr = outWriter

	err := cmd.Run()
	finishedAt := nowFn()

	exitCode := 0
	timedOut := false
	if err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			timedOut = true
			exitCode = 124
		} else {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				exitCode = exitErr.ExitCode()
			} else {
				exitCode = 1
				_, _ = fmt.Fprintf(tailBuf, "\ncronctl exec error: %v\n", err)
			}
		}
	}

	rec := model.RunRecord{
		RunID:      fmt.Sprintf("%s-%d", startedAt.UTC().Format("20060102T150405Z"), startedAt.UnixNano()%100000),
		JobName:    job.Name,
		StartedAt:  startedAt,
		FinishedAt: finishedAt,
		DurationMs: finishedAt.Sub(startedAt).Milliseconds(),
		ExitCode:   exitCode,
		TimedOut:   timedOut,
		Manual:     opts.Manual,
		OutputTail: strings.TrimSpace(tailBuf.String()),
	}

	if shouldNotify(job, rec, opts) {
		status, nerr := r.dispatchNotifications(ctx, job, rec)
		rec.NotifyStatus = status
		if nerr != nil {
			rec.NotifyError = nerr.Error()
		}
	}

	if r.Store != nil {
		if saveErr := r.Store.AppendHistory(rec); saveErr != nil {
			return rec, fmt.Errorf("写入执行历史失败: %w", saveErr)
		}
	}
	return rec, nil
}

func shouldNotify(job model.Job, rec model.RunRecord, opts Options) bool {
	if !opts.SendNotify || len(job.Notify) == 0 {
		return false
	}
	switch job.NotifyOn {
	case model.NotifyOnAlways:
		return true
	case model.NotifyOnNever:
		return false
	default: // fail
		return !rec.Success()
	}
}

func (r *Runner) dispatchNotifications(ctx context.Context, job model.Job, rec model.RunRecord) (string, error) {
	if r.Store == nil || r.Sender == nil {
		return "skipped", nil
	}
	host, _ := os.Hostname()
	if host == "" {
		host = "unknown-host"
	}
	ev := notify.BuildEvent(host, rec)

	var errs []string
	sent := 0
	for _, chName := range job.Notify {
		ch, err := r.Store.GetNotifier(chName)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", chName, err))
			continue
		}
		if err := r.Sender.Send(ctx, ch, ev); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", chName, err))
			continue
		}
		sent++
	}

	if len(errs) > 0 {
		if sent > 0 {
			return "partial", errors.New(strings.Join(errs, "; "))
		}
		return "failed", errors.New(strings.Join(errs, "; "))
	}
	if sent > 0 {
		return "sent", nil
	}
	return "skipped", nil
}

func buildEnv(extra map[string]string) []string {
	base := os.Environ()
	if len(extra) == 0 {
		return base
	}
	envMap := make(map[string]string, len(base)+len(extra))
	for _, kv := range base {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			envMap[k] = v
		}
	}
	for k, v := range extra {
		envMap[k] = v
	}
	keys := make([]string, 0, len(envMap))
	for k := range envMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+envMap[k])
	}
	return out
}

// tailBuffer retains only the last maxBytes written to it (thread-safe).
type tailBuffer struct {
	mu       sync.Mutex
	maxBytes int
	buf      bytes.Buffer
}

func newTailBuffer(maxBytes int) *tailBuffer {
	return &tailBuffer{maxBytes: maxBytes}
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if len(p) >= t.maxBytes {
		t.buf.Reset()
		_, _ = t.buf.Write(p[len(p)-t.maxBytes:])
		return len(p), nil
	}
	if t.buf.Len()+len(p) > t.maxBytes {
		overflow := t.buf.Len() + len(p) - t.maxBytes
		t.buf.Next(overflow)
	}
	_, _ = t.buf.Write(p)
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.String()
}
