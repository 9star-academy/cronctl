package ui

import (
	"strings"
	"testing"

	"github.com/9star-academy/cronctl/internal/model"
)

func TestPaletteAndCadence(t *testing.T) {
	plain := Choose(false, "xterm-256color", "truecolor", false)
	if plain.Enabled {
		t.Fatalf("non-tty should disable colors")
	}
	if plain.Paint("hello", plain.Accent) != "hello" {
		t.Fatalf("plain paint should be no-op")
	}

	tc := Choose(true, "xterm-ghostty", "truecolor", false)
	if !tc.Enabled || !strings.Contains(tc.Accent, "218;119;86") {
		t.Fatalf("expected terracotta truecolor palette, got %+v", tc)
	}
	if !strings.Contains(tc.RenderLogo(), "\x1b[") {
		t.Fatalf("expected ANSI sequences in rendered logo")
	}

	records := []model.RunRecord{
		{ExitCode: 0},
		{ExitCode: 1},
		{TimedOut: true, ExitCode: 124},
	}
	got := CadencePlain(records)
	want := "· · · · ■ × ◔"
	if got != want {
		t.Fatalf("CadencePlain = %q, want %q", got, want)
	}
}
