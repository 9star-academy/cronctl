package ui

import (
	"io"
	"os"
	"strings"

	"github.com/9star-academy/cronctl/internal/model"
)

const LogoRaw = "" +
	" ██████╗██████╗  ██████╗ ███╗   ██╗ ██████╗████████╗██╗     \n" +
	"██╔════╝██╔══██╗██╔═══██╗████╗  ██║██╔════╝╚══██╔══╝██║     \n" +
	"██║     ██████╔╝██║   ██║██╔██╗ ██║██║        ██║   ██║     \n" +
	"██║     ██╔══██╗██║   ██║██║╚██╗██║██║        ██║   ██║     \n" +
	"╚██████╗██║  ██║╚██████╔╝██║ ╚████║╚██████╗   ██║   ███████╗\n" +
	" ╚═════╝╚═╝  ╚═╝ ╚═════╝ ╚═╝  ╚═══╝ ╚═════╝   ╚═╝   ╚══════╝"

// Palette defines ANSI SGR escape parameters (empty strings mean plain-text mode).
type Palette struct {
	Enabled bool
	Accent  string
	Shadow  string
	Bold    string
	Dim     string
	OK      string
	Err     string
	Warn    string
	RowHi   string
}

// ForWriter returns an appropriate terminal Palette for w (respects TTY, TERM, COLORTERM, NO_COLOR).
func ForWriter(w io.Writer) Palette {
	f, ok := w.(*os.File)
	if !ok {
		return Palette{}
	}
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return Palette{}
	}
	return Choose(true, os.Getenv("TERM"), os.Getenv("COLORTERM"), os.Getenv("NO_COLOR") != "")
}

// IsTTY reports whether f is connected to an interactive terminal.
func IsTTY(r any) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// Choose selects TrueColor, 256-color, 16-color, or plain Palette.
func Choose(tty bool, term, colorterm string, noColor bool) Palette {
	if !tty || term == "" || term == "dumb" || noColor {
		return Palette{}
	}
	switch {
	case colorterm == "truecolor" || colorterm == "24bit" || term == "xterm-kitty" || term == "xterm-ghostty" || strings.Contains(term, "direct"):
		// cronctl signature palette: Warm Charcoal #151413 + Terracotta #DA7756
		return Palette{
			Enabled: true,
			Accent:  "38;2;218;119;86",
			Shadow:  "38;2;108;62;46",
			Bold:    "1;38;2;240;238;232",
			Dim:     "38;2;133;126;117",
			OK:      "38;2;108;194;147",
			Err:     "38;2;223;108;117",
			Warn:    "38;2;223;176;98",
			RowHi:   "48;2;38;34;30",
		}
	case strings.Contains(term, "256color"):
		return Palette{
			Enabled: true,
			Accent:  "38;5;173",
			Shadow:  "38;5;95",
			Bold:    "1;38;5;255",
			Dim:     "38;5;244",
			OK:      "38;5;114",
			Err:     "38;5;167",
			Warn:    "38;5;179",
			RowHi:   "48;5;235",
		}
	default:
		return Palette{
			Enabled: true,
			Accent:  "33",
			Shadow:  "90",
			Bold:    "1;37",
			Dim:     "90",
			OK:      "32",
			Err:     "31",
			Warn:    "33",
			RowHi:   "100",
		}
	}
}

func (p Palette) Paint(text, code string) string {
	if !p.Enabled || code == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func (p Palette) Rule(width int) string {
	if width <= 0 {
		width = 76
	}
	return p.Paint(strings.Repeat("─", width), p.Dim)
}

// RenderLogo renders the dual-tone ANSI Shadow CRONCTL block logo.
func (p Palette) RenderLogo() string {
	if !p.Enabled {
		return LogoRaw
	}
	var b strings.Builder
	b.Grow(len(LogoRaw) * 2)
	for _, r := range LogoRaw {
		switch r {
		case '█':
			b.WriteString("\x1b[")
			b.WriteString(p.Accent)
			b.WriteString("m█\x1b[0m")
		case '╔', '╗', '╚', '╝', '═', '║':
			b.WriteString("\x1b[")
			b.WriteString(p.Shadow)
			b.WriteString("m")
			b.WriteRune(r)
			b.WriteString("\x1b[0m")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// CadencePlain returns the 7-slot plain-text cadence string (oldest -> newest).
func CadencePlain(records []model.RunRecord) string {
	const slots = 7
	start := 0
	if len(records) > slots {
		start = len(records) - slots
	}
	recent := records[start:]
	parts := make([]string, 0, slots)
	for i := 0; i < slots-len(recent); i++ {
		parts = append(parts, "·")
	}
	for _, r := range recent {
		switch {
		case r.TimedOut:
			parts = append(parts, "◔")
		case r.ExitCode == 0:
			parts = append(parts, "■")
		default:
			parts = append(parts, "×")
		}
	}
	return strings.Join(parts, " ")
}

// Cadence returns the 7-slot colored cadence string.
func (p Palette) Cadence(records []model.RunRecord) string {
	const slots = 7
	start := 0
	if len(records) > slots {
		start = len(records) - slots
	}
	recent := records[start:]
	parts := make([]string, 0, slots)
	for i := 0; i < slots-len(recent); i++ {
		parts = append(parts, p.Paint("·", p.Dim))
	}
	for _, r := range recent {
		switch {
		case r.TimedOut:
			parts = append(parts, p.Paint("◔", p.Warn))
		case r.ExitCode == 0:
			parts = append(parts, p.Paint("■", p.OK))
		default:
			parts = append(parts, p.Paint("×", p.Err))
		}
	}
	return strings.Join(parts, " ")
}
