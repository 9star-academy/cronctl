package systemd

import (
	"fmt"
	"strings"

	"github.com/9star-academy/cronctl/internal/model"
	"github.com/9star-academy/cronctl/internal/store"
)

// RenderOptions controls how systemd unit files are generated.
type RenderOptions struct {
	BinaryPath string
	ConfigDir  string
	HistoryDir string
}

// RenderService generates the systemd .service unit content for a job.
func RenderService(job model.Job, opts RenderOptions) string {
	bin := opts.BinaryPath
	if bin == "" {
		bin = "/usr/local/bin/cronctl"
	}

	execArgs := []string{quoteSystemdArg(bin)}
	if opts.ConfigDir != "" && opts.ConfigDir != store.DefaultConfigDir {
		execArgs = append(execArgs, "--config-dir", quoteSystemdArg(opts.ConfigDir))
	}
	if opts.HistoryDir != "" && opts.HistoryDir != store.DefaultHistoryDir {
		execArgs = append(execArgs, "--history-dir", quoteSystemdArg(opts.HistoryDir))
	}
	execArgs = append(execArgs, "_run", quoteSystemdArg(job.Name))

	desc := fmt.Sprintf("cronctl job: %s", job.Name)
	if strings.TrimSpace(job.Description) != "" {
		desc = fmt.Sprintf("cronctl job: %s (%s)", job.Name, sanitizeUnitLine(job.Description))
	}

	var b strings.Builder
	b.WriteString("# Managed by cronctl. Do not edit manually.\n")
	b.WriteString("[Unit]\n")
	fmt.Fprintf(&b, "Description=%s\n", desc)
	b.WriteString("After=network-online.target\n")
	b.WriteString("Wants=network-online.target\n\n")
	b.WriteString("[Service]\n")
	b.WriteString("Type=oneshot\n")
	fmt.Fprintf(&b, "ExecStart=%s\n", strings.Join(execArgs, " "))
	b.WriteString("StandardOutput=journal\n")
	b.WriteString("StandardError=journal\n")
	fmt.Fprintf(&b, "SyslogIdentifier=%s\n", job.UnitBase())
	return b.String()
}

// RenderTimer generates the systemd .timer unit content for a job.
func RenderTimer(job model.Job) string {
	desc := fmt.Sprintf("cronctl timer: %s (%s)", job.Name, sanitizeUnitLine(job.ScheduleRaw))

	var b strings.Builder
	b.WriteString("# Managed by cronctl. Do not edit manually.\n")
	b.WriteString("[Unit]\n")
	fmt.Fprintf(&b, "Description=%s\n\n", desc)
	b.WriteString("[Timer]\n")
	fmt.Fprintf(&b, "OnCalendar=%s\n", job.OnCalendar)
	if job.Persistent {
		b.WriteString("Persistent=true\n")
	}
	if job.JitterSec > 0 {
		fmt.Fprintf(&b, "RandomizedDelaySec=%ds\n", job.JitterSec)
	}
	b.WriteString("AccuracySec=1s\n")
	fmt.Fprintf(&b, "Unit=%s.service\n\n", job.UnitBase())
	b.WriteString("[Install]\n")
	b.WriteString("WantedBy=timers.target\n")
	return b.String()
}

func quoteSystemdArg(arg string) string {
	if !strings.ContainsAny(arg, " \t\n\"'\\") {
		return arg
	}
	escaped := strings.ReplaceAll(arg, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

func sanitizeUnitLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}
