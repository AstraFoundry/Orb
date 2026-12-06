package application

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// cron is a five-field schedule in the local zone: minute hour day month weekday.
type cron struct {
	minute cronField
	hour   cronField
	dom    cronField
	month  cronField
	dow    cronField
}

type cronField struct {
	// any is set only for a literal "*", which the day-of-month / weekday
	// pair treats as unrestricted (standard cron OR semantics).
	any bool
	set [60]bool
}

// parseCron parses a five-field cron expression. Fields accept stars, ranges,
// lists, and steps ("*/15", "1-5", "1,2,10-12/2"). Weekday 0 and 7 are Sunday.
func parseCron(spec string) (cron, error) {
	fields := strings.Fields(spec)
	if len(fields) != 5 {
		return cron{}, fmt.Errorf("a schedule needs five fields, not %d", len(fields))
	}
	var c cron
	var err error
	if c.minute, err = parseCronField(fields[0], 0, 59, false); err != nil {
		return cron{}, fmt.Errorf("minute: %w", err)
	}
	if c.hour, err = parseCronField(fields[1], 0, 23, false); err != nil {
		return cron{}, fmt.Errorf("hour: %w", err)
	}
	if c.dom, err = parseCronField(fields[2], 1, 31, false); err != nil {
		return cron{}, fmt.Errorf("day: %w", err)
	}
	if c.month, err = parseCronField(fields[3], 1, 12, false); err != nil {
		return cron{}, fmt.Errorf("month: %w", err)
	}
	if c.dow, err = parseCronField(fields[4], 0, 7, true); err != nil {
		return cron{}, fmt.Errorf("weekday: %w", err)
	}
	return c, nil
}

func parseCronField(expr string, min, max int, dow bool) (cronField, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return cronField{}, fmt.Errorf("empty field")
	}
	var f cronField
	if expr == "*" {
		f.any = true
	}
	for _, part := range strings.Split(expr, ",") {
		if err := addCronPart(&f, strings.TrimSpace(part), min, max, dow); err != nil {
			return cronField{}, err
		}
	}
	return f, nil
}

func addCronPart(f *cronField, part string, min, max int, dow bool) error {
	if part == "" {
		return fmt.Errorf("empty list entry")
	}
	step := 1
	body := part
	if left, right, ok := strings.Cut(part, "/"); ok {
		body = left
		n, err := strconv.Atoi(right)
		if err != nil || n <= 0 {
			return fmt.Errorf("bad step %q", right)
		}
		step = n
	}
	start, end := min, max
	switch {
	case body == "*":
	case strings.Contains(body, "-"):
		lo, hi, _ := strings.Cut(body, "-")
		var err error
		if start, err = strconv.Atoi(lo); err != nil {
			return fmt.Errorf("bad value %q", lo)
		}
		if end, err = strconv.Atoi(hi); err != nil {
			return fmt.Errorf("bad value %q", hi)
		}
	default:
		n, err := strconv.Atoi(body)
		if err != nil {
			return fmt.Errorf("bad value %q", body)
		}
		start, end = n, n
	}
	if start < min || end > max || start > end {
		return fmt.Errorf("%s is outside %d-%d", part, min, max)
	}
	for v := start; v <= end; v += step {
		n := v
		if dow && n == 7 {
			n = 0
		}
		f.set[n] = true
	}
	return nil
}

func (f cronField) match(v int) bool {
	if v < 0 || v >= len(f.set) {
		return false
	}
	return f.set[v]
}

func (c cron) matches(t time.Time) bool {
	if !c.minute.match(t.Minute()) || !c.hour.match(t.Hour()) || !c.month.match(int(t.Month())) {
		return false
	}
	dom := c.dom.match(t.Day())
	dow := c.dow.match(int(t.Weekday()))
	switch {
	case c.dom.any && c.dow.any:
		return true
	case c.dom.any:
		return dow
	case c.dow.any:
		return dom
	default:
		// Both restricted: cron fires when either field matches.
		return dom || dow
	}
}

// nextCron returns the next fire strictly after `from`, in from's location.
func nextCron(spec string, from time.Time) (time.Time, error) {
	c, err := parseCron(spec)
	if err != nil {
		return time.Time{}, err
	}
	loc := from.Location()
	t := from.In(loc)
	cur := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc)
	if !cur.After(from) {
		cur = cur.Add(time.Minute)
	}
	// A year of minutes covers every 5-field expression.
	for i := 0; i < 366*24*60; i++ {
		if c.matches(cur) {
			return cur, nil
		}
		cur = cur.Add(time.Minute)
	}
	return time.Time{}, fmt.Errorf("schedule %q never fires", spec)
}
