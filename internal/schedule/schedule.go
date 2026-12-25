package schedule

import (
	"fmt"
	"strconv"
	"strings"
)

var weekdayMap = map[string]string{
	"0":   "Sun",
	"7":   "Sun",
	"sun": "Sun",
	"1":   "Mon",
	"mon": "Mon",
	"2":   "Tue",
	"tue": "Tue",
	"3":   "Wed",
	"wed": "Wed",
	"4":   "Thu",
	"thu": "Thu",
	"5":   "Fri",
	"fri": "Fri",
	"6":   "Sat",
	"sat": "Sat",
}

// ParseEvery converts a human-readable interval or schedule into a systemd OnCalendar string.
// Supported examples:
//   - "5m", "15m", "30m", "1h", "6h", "12h"
//   - "hourly", "daily", "weekly", "monthly"
//   - "daily 03:30", "day@03:30"
//   - "weekly sun 04:00", "mon 09:00", "fri 18:30"
//   - "monthly 1 02:00", "monthly 15 03:30"
func ParseEvery(spec string) (string, error) {
	s := strings.TrimSpace(strings.ToLower(spec))
	if s == "" {
		return "", fmt.Errorf("--every 不能为空")
	}

	// Normalize "day@03:30" -> "daily 03:30"
	if strings.HasPrefix(s, "day@") {
		s = "daily " + strings.TrimPrefix(s, "day@")
	}

	switch s {
	case "hourly":
		return "*-*-* *:00:00", nil
	case "daily":
		return "*-*-* 00:00:00", nil
	case "weekly":
		return "Mon *-*-* 00:00:00", nil
	case "monthly":
		return "*-*-01 00:00:00", nil
	}

	// Short interval: e.g. "5m", "1h", "6h"
	if !strings.Contains(s, " ") {
		if strings.HasSuffix(s, "m") {
			n, err := strconv.Atoi(strings.TrimSuffix(s, "m"))
			if err != nil || n < 1 || n > 59 {
				return "", fmt.Errorf("无效的分钟间隔 %q，范围应为 1m~59m", spec)
			}
			if 60%n != 0 && n != 1 {
				return "", fmt.Errorf("分钟间隔 %q 必须能整除 60（例如 1m, 2m, 5m, 10m, 15m, 20m, 30m）", spec)
			}
			if n == 1 {
				return "*-*-* *:*:00", nil
			}
			return fmt.Sprintf("*-*-* *:0/%d:00", n), nil
		}
		if strings.HasSuffix(s, "h") {
			n, err := strconv.Atoi(strings.TrimSuffix(s, "h"))
			if err != nil || n < 1 || n > 23 {
				return "", fmt.Errorf("无效的小时间隔 %q，范围应为 1h~23h", spec)
			}
			if 24%n != 0 && n != 1 {
				return "", fmt.Errorf("小时间隔 %q 必须能整除 24（例如 1h, 2h, 3h, 4h, 6h, 8h, 12h）", spec)
			}
			if n == 1 {
				return "*-*-* *:00:00", nil
			}
			return fmt.Sprintf("*-*-* 0/%d:00:00", n), nil
		}
		return "", fmt.Errorf("无法解析 --every %q；示例: 5m, 1h, \"daily 03:00\", \"weekly sun 04:00\", \"monthly 1 02:00\"", spec)
	}

	parts := strings.Fields(s)
	switch parts[0] {
	case "daily":
		if len(parts) != 2 {
			return "", fmt.Errorf("daily 格式应为 \"daily HH:MM\"，收到 %q", spec)
		}
		hhmm, err := parseHHMM(parts[1])
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("*-*-* %s:00", hhmm), nil

	case "weekly":
		if len(parts) == 2 {
			hhmm, err := parseHHMM(parts[1])
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Mon *-*-* %s:00", hhmm), nil
		}
		if len(parts) == 3 {
			day, ok := weekdayMap[parts[1]]
			if !ok {
				return "", fmt.Errorf("无效的星期 %q，支持 mon~sun", parts[1])
			}
			hhmm, err := parseHHMM(parts[2])
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%s *-*-* %s:00", day, hhmm), nil
		}
		return "", fmt.Errorf("weekly 格式应为 \"weekly [mon..sun] HH:MM\"，收到 %q", spec)

	case "monthly":
		if len(parts) == 3 {
			dom, err := strconv.Atoi(parts[1])
			if err != nil || dom < 1 || dom > 31 {
				return "", fmt.Errorf("monthly 日期必须在 1~31 之间，收到 %q", parts[1])
			}
			hhmm, err := parseHHMM(parts[2])
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("*-*-%02d %s:00", dom, hhmm), nil
		}
		return "", fmt.Errorf("monthly 格式应为 \"monthly <1-31> HH:MM\"，收到 %q", spec)

	default:
		// Support "<weekday> HH:MM", e.g. "mon 09:00"
		if day, ok := weekdayMap[parts[0]]; ok && len(parts) == 2 {
			hhmm, err := parseHHMM(parts[1])
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%s *-*-* %s:00", day, hhmm), nil
		}
		return "", fmt.Errorf("无法解析 --every %q；示例: 5m, 1h, \"daily 03:00\", \"mon 09:00\", \"monthly 1 02:00\"", spec)
	}
}

// ParseCron converts a standard 5-field cron expression ("min hour dom month dow")
// into a systemd OnCalendar expression.
func ParseCron(expr string) (string, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return "", fmt.Errorf("cron 表达式必须包含 5 个字段（分 时 日 月 周），收到 %d 个: %q", len(fields), expr)
	}

	minPart, err := convertNumericField(fields[0], 0, 59, true)
	if err != nil {
		return "", fmt.Errorf("cron 分钟字段无效: %w", err)
	}
	hourPart, err := convertNumericField(fields[1], 0, 23, true)
	if err != nil {
		return "", fmt.Errorf("cron 小时字段无效: %w", err)
	}
	domPart, err := convertNumericField(fields[2], 1, 31, false)
	if err != nil {
		return "", fmt.Errorf("cron 日期字段无效: %w", err)
	}
	monthPart, err := convertNumericField(fields[3], 1, 12, false)
	if err != nil {
		return "", fmt.Errorf("cron 月份字段无效: %w", err)
	}
	dowPart, err := convertDowField(fields[4])
	if err != nil {
		return "", fmt.Errorf("cron 星期字段无效: %w", err)
	}

	if domPart != "*" && dowPart != "" {
		return "", fmt.Errorf("暂不支持同时指定日期(%s)和星期(%s)，请将其中一个设为 *", fields[2], fields[4])
	}

	datePart := fmt.Sprintf("*-%s-%s", monthPart, domPart)
	timePart := fmt.Sprintf("%s:%s:00", hourPart, minPart)
	if dowPart != "" {
		return fmt.Sprintf("%s %s %s", dowPart, datePart, timePart), nil
	}
	return fmt.Sprintf("%s %s", datePart, timePart), nil
}

func parseHHMM(raw string) (string, error) {
	parts := strings.Split(raw, ":")
	if len(parts) != 2 {
		return "", fmt.Errorf("时间格式应为 HH:MM，收到 %q", raw)
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 23 {
		return "", fmt.Errorf("小时必须在 00~23 之间，收到 %q", raw)
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil || m < 0 || m > 59 {
		return "", fmt.Errorf("分钟必须在 00~59 之间，收到 %q", raw)
	}
	return fmt.Sprintf("%02d:%02d", h, m), nil
}

func convertNumericField(field string, minVal, maxVal int, padZero bool) (string, error) {
	if field == "*" {
		return "*", nil
	}
	items := strings.Split(field, ",")
	out := make([]string, 0, len(items))
	for _, item := range items {
		converted, err := convertNumericItem(item, minVal, maxVal, padZero)
		if err != nil {
			return "", err
		}
		out = append(out, converted)
	}
	return strings.Join(out, ","), nil
}

func convertNumericItem(item string, minVal, maxVal int, padZero bool) (string, error) {
	if item == "" {
		return "", fmt.Errorf("空项")
	}
	formatNum := func(v int) string {
		if padZero {
			return fmt.Sprintf("%02d", v)
		}
		return fmt.Sprintf("%02d", v)
	}

	// Step syntax: base/step
	base := item
	step := ""
	if idx := strings.Index(item, "/"); idx >= 0 {
		base = item[:idx]
		step = item[idx+1:]
		s, err := strconv.Atoi(step)
		if err != nil || s < 1 || s > maxVal {
			return "", fmt.Errorf("步长 %q 超出范围", step)
		}
		step = strconv.Itoa(s)
	}

	if base == "*" {
		if step == "" {
			return "*", nil
		}
		return fmt.Sprintf("%d/%s", minVal, step), nil
	}

	if strings.Contains(base, "-") {
		bounds := strings.Split(base, "-")
		if len(bounds) != 2 {
			return "", fmt.Errorf("无效范围 %q", item)
		}
		start, err := strconv.Atoi(bounds[0])
		if err != nil || start < minVal || start > maxVal {
			return "", fmt.Errorf("起始值 %q 超出 %d~%d", bounds[0], minVal, maxVal)
		}
		end, err := strconv.Atoi(bounds[1])
		if err != nil || end < minVal || end > maxVal || end < start {
			return "", fmt.Errorf("结束值 %q 无效", bounds[1])
		}
		if step != "" {
			return fmt.Sprintf("%s..%s/%s", formatNum(start), formatNum(end), step), nil
		}
		return fmt.Sprintf("%s..%s", formatNum(start), formatNum(end)), nil
	}

	val, err := strconv.Atoi(base)
	if err != nil || val < minVal || val > maxVal {
		return "", fmt.Errorf("数值 %q 超出 %d~%d", base, minVal, maxVal)
	}
	if step != "" {
		return fmt.Sprintf("%s/%s", formatNum(val), step), nil
	}
	return formatNum(val), nil
}

func convertDowField(field string) (string, error) {
	f := strings.ToLower(strings.TrimSpace(field))
	if f == "*" || f == "?" {
		return "", nil
	}
	items := strings.Split(f, ",")
	out := make([]string, 0, len(items))
	for _, item := range items {
		if strings.Contains(item, "/") {
			return "", fmt.Errorf("星期字段暂不支持步长语法 %q", item)
		}
		if strings.Contains(item, "-") {
			bounds := strings.Split(item, "-")
			if len(bounds) != 2 {
				return "", fmt.Errorf("无效星期范围 %q", item)
			}
			d1, ok1 := weekdayMap[bounds[0]]
			d2, ok2 := weekdayMap[bounds[1]]
			if !ok1 || !ok2 {
				return "", fmt.Errorf("无效星期 %q", item)
			}
			out = append(out, d1+".."+d2)
			continue
		}
		d, ok := weekdayMap[item]
		if !ok {
			return "", fmt.Errorf("无效星期 %q", item)
		}
		out = append(out, d)
	}
	return strings.Join(out, ","), nil
}
