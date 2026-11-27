package sqlite

import (
	"fmt"
	"time"
)

// stampLayout is how every time is stored: UTC, one fixed width, so text
// order is time order and a range query uses its index.
const (
	stampLayout = "2006-01-02T15:04:05.000000Z"
	dayLayout   = time.DateOnly
)

func stamp(t time.Time) string { return t.UTC().Format(stampLayout) }

// at scans a stored time into t.
func at(t *time.Time) scanTime { return scanTime{t} }

type scanTime struct{ t *time.Time }

func (s scanTime) Scan(src any) error {
	var text string
	switch v := src.(type) {
	case string:
		text = v
	case []byte:
		text = string(v)
	case time.Time:
		*s.t = v.UTC()
		return nil
	default:
		return fmt.Errorf("a time column held %T", src)
	}
	layout := stampLayout
	if len(text) == len(dayLayout) {
		layout = dayLayout
	}
	parsed, err := time.Parse(layout, text)
	*s.t = parsed
	return err
}
