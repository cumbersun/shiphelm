package logic

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"
)

func toUnixTimestamp(value time.Time) int64 {
	return value.UTC().Unix()
}

func parseRFC3339ToUnixTimestamp(value *string) *int64 {
	if value == nil {
		return nil
	}

	parsed, err := parseScheduleDateTime("", *value)
	if err != nil {
		return nil
	}

	ts := parsed.UTC().Unix()
	return &ts
}

func nullableTimeToUnixTimestamp(value time.Time, valid bool) *int64 {
	if !valid {
		return nil
	}

	ts := toUnixTimestamp(value)
	return &ts
}

// nullableTimeToDateString 将可空时间格式化为 YYYY-MM-DD（用于 date 列对外暴露）。
func nullableTimeToDateString(value time.Time, valid bool) *string {
	if !valid {
		return nil
	}
	s := value.Format(time.DateOnly)
	return &s
}

// optionalTimeStringToDateString 将 RFC3339 / YYYY-MM-DD 字符串规范为 YYYY-MM-DD。
func optionalTimeStringToDateString(value *string) *string {
	if value == nil {
		return nil
	}
	parsed, err := parseExpectedGoLive(*value)
	if err != nil {
		return nil
	}
	s := parsed.Format(time.DateOnly)
	return &s
}

func parseExpectedGoLive(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if parsed, err := time.Parse(time.DateOnly, raw); err == nil {
		return parsed.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("expectedGoLive must be YYYY-MM-DD")
}

func parseScheduleDateTime(fieldName, raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw != "" {
		if unixSeconds, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return time.Unix(unixSeconds, 0).UTC(), nil
		}
	}
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return parsed, nil
	}
	if parsed, err := time.Parse(time.DateOnly, raw); err == nil {
		return parsed.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("%s must be RFC3339 or YYYY-MM-DD", fieldName)
}

func nullableDecimalStringToFloat64(value sql.NullString) (*float64, error) {
	if !value.Valid || strings.TrimSpace(value.String) == "" {
		return nil, nil
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value.String), 64)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}
