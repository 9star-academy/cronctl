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

// Execute runs the given job command (with per-job lock and optional retry),
// persists the RunRecord, and sends failure or recovery notifications if configured.
func (r *Runner) Execute(ctx context.Context, job model.Job, opts Options) (model.RunRecord, error) {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	if r.Store != nil {
		unlock, err := r.Store.TryLockJob(job.Name)
		if err != nil {
			return model.RunRecord{}, err
		}
		defer unlock()
	}

	wasFailing := false
	if r.Store != nil {
		if prev, err := r.Store.ReadHistory(job.Name, 5); err == nil && store.ConsecutiveFailures(prev) > 0 {
			wasFailing = true
		}
	}

	maxAttempts := 1
	if job.Retry > 0 {
		maxAttempts += job.Retry
	}
	retryDelay := time.Duration(job.RetryDelaySec) * time.Second
	if retryDelay <= 0 && job.Retry > 0 {
		retryDelay = 5 * time.Second
	}

	startedAt := nowFn()
	var (
		exitCode int
		timedOut bool
		tailOut  string
		attempts int
	)

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		attempts = attempt
		exitCode, timedOut, tailOut = r.runOnce(ctx, job, opts)
		if !timedOut && exitCode == 0 {
			break
		}
		if attempt < maxAttempts {
			if opts.StreamOutput != nil {
				_, _ = fmt.Fprintf(opts.StreamOutput, "\n[cronctl] 第 %d/%d 次执行失败 (exit=%d)，%s 后重试...\n", attempt, maxAttempts, exitCode, retryDelay)
			}
			timer := time.NewTimer(retryDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				goto done
			case <-timer.C:
			}
		}
	}

done:
	finishedAt := nowFn()
	rec := model.RunRecord{
		RunID:      fmt.Sprintf("%s-%d", startedAt.UTC().Format("20060102T150405Z"), startedAt.UnixNano()%100000),
		JobName:    job.Name,
		StartedAt:  startedAt,
		FinishedAt: finishedAt,
		DurationMs: finishedAt.Sub(startedAt).Milliseconds(),
		ExitCode:   exitCode,
		Attempts:   attempts,
		TimedOut:   timedOut,
		Manual:     opts.Manual,
		Recovered:  wasFailing && !timedOut && exitCode == 0,
		OutputTail: tailOut,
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

func (r *Runner) runOnce(ctx context.Context, job model.Job, opts Options) (int, bool, string) {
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
			return 1, false, err.Error()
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
	return exitCode, timedOut, strings.TrimSpace(tailBuf.String())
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
	default: // fail (+ automatic recovery notification)
		return !rec.Success() || rec.Recovered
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
