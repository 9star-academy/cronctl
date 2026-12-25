package schedule

import "testing"

func TestParseEvery(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"1m", "*-*-* *:*:00"},
		{"5m", "*-*-* *:0/5:00"},
		{"15m", "*-*-* *:0/15:00"},
		{"1h", "*-*-* *:00:00"},
		{"6h", "*-*-* 0/6:00:00"},
		{"hourly", "*-*-* *:00:00"},
		{"daily", "*-*-* 00:00:00"},
		{"daily 03:30", "*-*-* 03:30:00"},
		{"day@04:15", "*-*-* 04:15:00"},
		{"weekly", "Mon *-*-* 00:00:00"},
		{"weekly sun 04:00", "Sun *-*-* 04:00:00"},
		{"fri 18:30", "Fri *-*-* 18:30:00"},
		{"monthly", "*-*-01 00:00:00"},
		{"monthly 15 02:30", "*-*-15 02:30:00"},
	}

	for _, tc := range cases {
		got, err := ParseEvery(tc.in)
		if err != nil {
			t.Errorf("ParseEvery(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseEvery(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{"", "7m", "5h", "daily 25:00", "daily 03:99", "monthly 32 01:00", "foo bar"}
	for _, in := range invalid {
		if got, err := ParseEvery(in); err == nil {
			t.Errorf("ParseEvery(%q) = %q, expected error", in, got)
		}
	}
}

func TestParseCron(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"*/5 * * * *", "*-*-* *:0/5:00"},
		{"30 3 * * *", "*-*-* 03:30:00"},
		{"0 9 * * 1-5", "Mon..Fri *-*-* 09:00:00"},
		{"0 0 1,15 * *", "*-*-01,15 00:00:00"},
		{"15 2 * * 0", "Sun *-*-* 02:15:00"},
		{"0 */6 * * *", "*-*-* 0/6:00:00"},
		{"10-40/10 8-18 * * mon,wed,fri", "Mon,Wed,Fri *-*-* 08..18:10..40/10:00"},
	}

	for _, tc := range cases {
		got, err := ParseCron(tc.in)
		if err != nil {
			t.Errorf("ParseCron(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseCron(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"* * *",
		"60 * * * *",
		"0 24 * * *",
		"0 0 1 * 1", // both dom and dow
		"0 0 * * 8",
	}
	for _, in := range invalid {
		if got, err := ParseCron(in); err == nil {
			t.Errorf("ParseCron(%q) = %q, expected error", in, got)
		}
	}
}
