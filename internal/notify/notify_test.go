package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/9star-academy/cronctl/internal/model"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSenderAllChannels(t *testing.T) {
	var lastPayload map[string]any
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			defer r.Body.Close()
			_ = json.NewDecoder(r.Body).Decode(&lastPayload)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewBufferString(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	sender := &Sender{Client: client}
	ev := BuildEvent("vps-01", model.RunRecord{
		JobName:    "db-backup",
		StartedAt:  time.Now(),
		DurationMs: 1250,
		ExitCode:   2,
		OutputTail: "pg_dump: connection refused",
	})

	channels := []model.Notifier{
		{Name: "b", Type: model.NotifierBark, URL: "https://api.day.app/test/"},
		{Name: "t", Type: model.NotifierTelegram, URL: "https://api.telegram.org/bottest/sendMessage", ChatID: "12345"},
		{Name: "f", Type: model.NotifierFeishu, URL: "https://open.feishu.cn/open-apis/bot/v2/hook/test"},
		{Name: "d", Type: model.NotifierDingTalk, URL: "https://oapi.dingtalk.com/robot/send?access_token=test"},
		{Name: "w", Type: model.NotifierWebhook, URL: "https://example.com/hook"},
	}

	for _, ch := range channels {
		lastPayload = nil
		if err := sender.Send(context.Background(), ch, ev); err != nil {
			t.Errorf("Send(%s) error: %v", ch.Type, err)
			continue
		}
		if len(lastPayload) == 0 {
			t.Errorf("Send(%s) received empty JSON payload", ch.Type)
		}
	}
}
