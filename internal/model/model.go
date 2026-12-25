package model

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	NotifyOnFail   = "fail"
	NotifyOnAlways = "always"
	NotifyOnNever  = "never"

	NotifierBark     = "bark"
	NotifierTelegram = "telegram"
	NotifierFeishu   = "feishu"
	NotifierDingTalk = "dingtalk"
	NotifierWebhook  = "webhook"
)

var validNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

// ValidateName checks whether a job or notifier name is safe for filenames and systemd unit names.
func ValidateName(name string) error {
	if !validNameRe.MatchString(name) {
		return fmt.Errorf("名称 %q 不合法：必须以字母或数字开头，长度 1~64，仅允许字母、数字、点、下划线和连字符", name)
	}
	if strings.Contains(name, "..") {
		return fmt.Errorf("名称 %q 不合法：不能包含连续点号", name)
	}
	return nil
}

// ValidateNotifyOn checks the notification policy.
func ValidateNotifyOn(mode string) error {
	switch mode {
	case NotifyOnFail, NotifyOnAlways, NotifyOnNever:
		return nil
	default:
		return fmt.Errorf("不支持的通知策略 %q，可选值: fail, always, never", mode)
	}
}

// ValidateNotifierType checks the notification channel type.
func ValidateNotifierType(typ string) error {
	switch typ {
	case NotifierBark, NotifierTelegram, NotifierFeishu, NotifierDingTalk, NotifierWebhook:
		return nil
	default:
		return fmt.Errorf("不支持的通知渠道类型 %q，可选值: bark, telegram, feishu, dingtalk, webhook", typ)
	}
}

// Job defines a managed scheduled task.
type Job struct {
	Name          string            `json:"name"`
	Description   string            `json:"description,omitempty"`
	ScheduleRaw   string            `json:"schedule_raw"`
	OnCalendar    string            `json:"on_calendar"`
	Command       string            `json:"command"`
	User          string            `json:"user,omitempty"`
	WorkDir       string            `json:"work_dir,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	TimeoutSec    int               `json:"timeout_sec"`
	JitterSec     int               `json:"jitter_sec,omitempty"`
	Retry         int               `json:"retry,omitempty"`
	RetryDelaySec int               `json:"retry_delay_sec,omitempty"`
	Persistent    bool              `json:"persistent"`
	Notify        []string          `json:"notify,omitempty"`
	NotifyOn      string            `json:"notify_on"`
	Paused        bool              `json:"paused"`
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

// UnitBase returns the systemd unit prefix for this job.
func (j Job) UnitBase() string {
	return "cronctl-" + j.Name
}

// Notifier defines a configured notification channel.
type Notifier struct {
	Name      string            `json:"name"`
	Type      string            `json:"type"`
	URL       string            `json:"url"`
	ChatID    string            `json:"chat_id,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// RunRecord records one execution of a job.
type RunRecord struct {
	RunID        string    `json:"run_id"`
	JobName      string    `json:"job_name"`
	StartedAt    time.Time `json:"started_at"`
	FinishedAt   time.Time `json:"finished_at"`
	DurationMs   int64     `json:"duration_ms"`
	ExitCode     int       `json:"exit_code"`
	Attempts     int       `json:"attempts,omitempty"`
	TimedOut     bool      `json:"timed_out,omitempty"`
	Manual       bool      `json:"manual,omitempty"`
	Recovered    bool      `json:"recovered,omitempty"`
	OutputTail   string    `json:"output_tail,omitempty"`
	NotifyStatus string    `json:"notify_status,omitempty"`
	NotifyError  string    `json:"notify_error,omitempty"`
}

// Success reports whether the execution exited cleanly without timing out.
func (r RunRecord) Success() bool {
	return !r.TimedOut && r.ExitCode == 0
}
