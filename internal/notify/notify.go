package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/9star-academy/cronctl/internal/model"
)

// Event represents a notification payload for a job execution (or test ping).
type Event struct {
	Host       string          `json:"host"`
	JobName    string          `json:"job"`
	Status     string          `json:"status"` // "OK", "FAIL", "TIMEOUT", "TEST"
	ExitCode   int             `json:"exit_code"`
	TimedOut   bool            `json:"timed_out"`
	DurationMs int64           `json:"duration_ms"`
	StartedAt  time.Time       `json:"started_at"`
	OutputTail string          `json:"output_tail,omitempty"`
	Title      string          `json:"title"`
	Summary    string          `json:"summary"`
	Record     model.RunRecord `json:"-"`
}

// Sender dispatches notification events to configured channels.
type Sender struct {
	Client *http.Client
}

// NewSender creates a Sender with a sensible HTTP timeout.
func NewSender() *Sender {
	return &Sender{
		Client: &http.Client{Timeout: 10 * time.Second},
	}
}

// ValidateURL checks that a notifier URL is valid http/https.
func ValidateURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("通知地址解析失败: %w", err)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("通知地址必须使用 https:// 或 http://，收到 %q", raw)
	}
	if u.Host == "" {
		return fmt.Errorf("通知地址缺少主机名: %q", raw)
	}
	return nil
}

// BuildEvent constructs a structured notification Event from a RunRecord.
func BuildEvent(host string, rec model.RunRecord) Event {
	status := "OK"
	emoji := "✅"
	if rec.Recovered {
		status = "RECOVERED"
		emoji = "✅"
	} else if rec.TimedOut {
		status = "TIMEOUT"
		emoji = "⏱️"
	} else if rec.ExitCode != 0 {
		status = "FAIL"
		emoji = "❌"
	}

	title := fmt.Sprintf("%s [cronctl] %s %s (%s)", emoji, rec.JobName, status, host)
	var b strings.Builder
	fmt.Fprintf(&b, "任务: %s\n", rec.JobName)
	fmt.Fprintf(&b, "主机: %s\n", host)
	if rec.Recovered {
		fmt.Fprintf(&b, "状态: 已恢复正常 (exit=0)\n")
	} else {
		fmt.Fprintf(&b, "状态: %s (exit=%d)\n", status, rec.ExitCode)
	}
	if rec.Attempts > 1 {
		fmt.Fprintf(&b, "尝试: 共 %d 次\n", rec.Attempts)
	}
	fmt.Fprintf(&b, "耗时: %s\n", (time.Duration(rec.DurationMs) * time.Millisecond).Round(time.Millisecond))
	fmt.Fprintf(&b, "时间: %s", rec.StartedAt.Format("2006-01-02 15:04:05"))
	if tail := strings.TrimSpace(rec.OutputTail); tail != "" {
		if len(tail) > 800 {
			tail = "...\n" + tail[len(tail)-800:]
		}
		fmt.Fprintf(&b, "\n\n输出尾部:\n%s", tail)
	}

	return Event{
		Host:       host,
		JobName:    rec.JobName,
		Status:     status,
		ExitCode:   rec.ExitCode,
		TimedOut:   rec.TimedOut,
		DurationMs: rec.DurationMs,
		StartedAt:  rec.StartedAt,
		OutputTail: rec.OutputTail,
		Title:      title,
		Summary:    b.String(),
		Record:     rec,
	}
}

// Send dispatches an Event to a single Notifier channel.
func (s *Sender) Send(ctx context.Context, ch model.Notifier, ev Event) error {
	if err := ValidateURL(ch.URL); err != nil {
		return err
	}

	var (
		endpoint = ch.URL
		body     []byte
		err      error
	)

	switch ch.Type {
	case model.NotifierBark:
		payload := map[string]any{
			"title": ev.Title,
			"body":  ev.Summary,
			"group": "cronctl",
		}
		body, err = json.Marshal(payload)

	case model.NotifierTelegram:
		if strings.TrimSpace(ch.ChatID) == "" {
			return fmt.Errorf("telegram 渠道 %q 缺少 chat_id", ch.Name)
		}
		payload := map[string]any{
			"chat_id": ch.ChatID,
			"text":    ev.Title + "\n\n" + ev.Summary,
		}
		body, err = json.Marshal(payload)

	case model.NotifierFeishu:
		payload := map[string]any{
			"msg_type": "text",
			"content": map[string]string{
				"text": ev.Title + "\n" + ev.Summary,
			},
		}
		body, err = json.Marshal(payload)

	case model.NotifierDingTalk:
		payload := map[string]any{
			"msg_type": "text",
			"text": map[string]string{
				"content": ev.Title + "\n" + ev.Summary,
			},
		}
		body, err = json.Marshal(payload)

	case model.NotifierWebhook:
		body, err = json.Marshal(ev)

	default:
		return fmt.Errorf("不支持的通知渠道类型: %s", ch.Type)
	}
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "cronctl/0.1")
	for k, v := range ch.Headers {
		req.Header.Set(k, v)
	}

	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("发送通知到 %s 失败: %w", ch.Name, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("通知渠道 %s 返回 HTTP %d: %s", ch.Name, resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return nil
}
