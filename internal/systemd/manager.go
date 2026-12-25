package systemd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/9star-academy/cronctl/internal/model"
)

const DefaultUnitDir = "/etc/systemd/system"

// Commander abstracts executing systemctl so unit tests can mock it without Linux/systemd.
type Commander interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

type execCommander struct{}

func (execCommander) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return stdout.String(), fmt.Errorf("%s %s 失败: %w (%s)", name, strings.Join(args, " "), err, msg)
		}
		return stdout.String(), fmt.Errorf("%s %s 失败: %w", name, strings.Join(args, " "), err)
	}
	return stdout.String(), nil
}

// TimerInfo holds live status queried from systemd for a job timer.
type TimerInfo struct {
	ActiveState string
	NextTrigger string
}

// Manager manages systemd .service and .timer units for cronctl jobs.
type Manager struct {
	UnitDir     string
	RenderOpts  RenderOptions
	Cmd         Commander
	SkipOSCheck bool
}

// NewManager creates a Manager with default Linux systemd settings.
func NewManager(unitDir string, opts RenderOptions) *Manager {
	if unitDir == "" {
		unitDir = DefaultUnitDir
	}
	return &Manager{
		UnitDir:    unitDir,
		RenderOpts: opts,
		Cmd:        execCommander{},
	}
}

func (m *Manager) ensureLinux() error {
	if m.SkipOSCheck {
		return nil
	}
	if runtime.GOOS != "linux" {
		return fmt.Errorf("systemd 调度仅支持 Linux（当前系统: %s）；可使用 --dry-run 预览生成的 unit 文件", runtime.GOOS)
	}
	return nil
}

// Install writes the .service and .timer unit files, reloads systemd, and enables/starts the timer unless paused.
func (m *Manager) Install(ctx context.Context, job model.Job) error {
	if err := m.ensureLinux(); err != nil {
		return err
	}
	if err := os.MkdirAll(m.UnitDir, 0o755); err != nil {
		return fmt.Errorf("创建 systemd 目录失败: %w", err)
	}

	servicePath := filepath.Join(m.UnitDir, job.UnitBase()+".service")
	timerPath := filepath.Join(m.UnitDir, job.UnitBase()+".timer")

	if err := os.WriteFile(servicePath, []byte(RenderService(job, m.RenderOpts)), 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", servicePath, err)
	}
	if err := os.WriteFile(timerPath, []byte(RenderTimer(job)), 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", timerPath, err)
	}

	if _, err := m.Cmd.Run(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	if job.Paused {
		_, err := m.Cmd.Run(ctx, "systemctl", "disable", "--now", job.UnitBase()+".timer")
		return err
	}
	_, err := m.Cmd.Run(ctx, "systemctl", "enable", "--now", job.UnitBase()+".timer")
	return err
}

// Pause disables and stops a job's timer.
func (m *Manager) Pause(ctx context.Context, job model.Job) error {
	if err := m.ensureLinux(); err != nil {
		return err
	}
	_, err := m.Cmd.Run(ctx, "systemctl", "disable", "--now", job.UnitBase()+".timer")
	return err
}

// Resume enables and starts a job's timer.
func (m *Manager) Resume(ctx context.Context, job model.Job) error {
	if err := m.ensureLinux(); err != nil {
		return err
	}
	_, err := m.Cmd.Run(ctx, "systemctl", "enable", "--now", job.UnitBase()+".timer")
	return err
}

// Remove disables the timer, deletes the unit files, and reloads systemd.
func (m *Manager) Remove(ctx context.Context, job model.Job) error {
	if err := m.ensureLinux(); err != nil {
		return err
	}
	_, _ = m.Cmd.Run(ctx, "systemctl", "disable", "--now", job.UnitBase()+".timer")
	_, _ = m.Cmd.Run(ctx, "systemctl", "stop", job.UnitBase()+".service")

	for _, suffix := range []string{".timer", ".service"} {
		p := filepath.Join(m.UnitDir, job.UnitBase()+suffix)
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("删除 %s 失败: %w", p, err)
		}
	}
	_, err := m.Cmd.Run(ctx, "systemctl", "daemon-reload")
	return err
}

// QueryTimer queries systemd for a timer's live active state and next trigger time.
// Returns an empty TimerInfo on non-Linux or when systemctl is unavailable.
func (m *Manager) QueryTimer(ctx context.Context, job model.Job) TimerInfo {
	if !m.SkipOSCheck && runtime.GOOS != "linux" {
		return TimerInfo{}
	}
	out, err := m.Cmd.Run(ctx, "systemctl", "show", job.UnitBase()+".timer",
		"--property=ActiveState,NextElapseUSecRealtime", "--no-pager")
	if err != nil {
		return TimerInfo{}
	}
	var info TimerInfo
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "ActiveState":
			info.ActiveState = v
		case "NextElapseUSecRealtime":
			if v != "" && v != "n/a" {
				info.NextTrigger = v
			}
		}
	}
	return info
}
