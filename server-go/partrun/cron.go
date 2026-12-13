package partrun

// Time words: durations as manifests write them (30s, 10m, 1h30m, 7d), and five-field cron
// expressions turned into what each runner needs: a systemd calendar, a launchd
// StartCalendarInterval, or the next time to run for the native runner.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	durationRe  = regexp.MustCompile(`^([0-9]+(s|m|h|d))+$`)
	durationBit = regexp.MustCompile(`([0-9]+)(s|m|h|d)`)
)

// ParseDuration reads 30s, 10m, 4h, 7d, or a run of them such as 1h30m.
func ParseDuration(s string) (time.Duration, bool) {
	if !durationRe.MatchString(s) {
		return 0, false
	}
	var d time.Duration
	for _, m := range durationBit.FindAllStringSubmatch(s, -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return 0, false
		}
		unit := map[string]time.Duration{"s": time.Second, "m": time.Minute, "h": time.Hour, "d": 24 * time.Hour}[m[2]]
		d += time.Duration(n) * unit
	}
	return d, true
}

// --- cron to a systemd calendar ---------------------------------------------------------------

// CalendarFromCron turns a five-field cron expression into the systemd calendar syntax. The
// common forms are translated exactly: *, a number, a range, a list, a range with a step, and
// */step. A field that cannot be translated is an error, never a guess.
func CalendarFromCron(expr string) (string, error) {
	f := strings.Fields(expr)
	if len(f) != 5 {
		return "", fmt.Errorf("expected 5 fields, found %d", len(f))
	}
	minute, err := calendarField(f[0], 0, 59, false)
	if err != nil {
		return "", fmt.Errorf("minute: %s", err)
	}
	hour, err := calendarField(f[1], 0, 23, false)
	if err != nil {
		return "", fmt.Errorf("hour: %s", err)
	}
	dom, err := calendarField(f[2], 1, 31, false)
	if err != nil {
		return "", fmt.Errorf("day of month: %s", err)
	}
	month, err := calendarField(f[3], 1, 12, false)
	if err != nil {
		return "", fmt.Errorf("month: %s", err)
	}
	dow, err := calendarField(f[4], 0, 7, true)
	if err != nil {
		return "", fmt.Errorf("weekday: %s", err)
	}
	date := "*-*-*"
	if month != "*" || dom != "*" {
		date = "*-" + month + "-" + dom
	}
	clock := hour + ":" + minute + ":00"
	if dow != "*" {
		return dow + " " + date + " " + clock, nil
	}
	return date + " " + clock, nil
}

// calendarField translates one cron field. A step or range is written with `..` and `/`, as
// systemd expects. Cron counts weekdays from Sunday 0 (and also 7); systemd names them.
func calendarField(field string, min, max int, weekday bool) (string, error) {
	parts := strings.Split(field, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return "", fmt.Errorf("empty value")
		}
		if part == "*" {
			out = append(out, "*")
			continue
		}
		step := 1
		if i := strings.IndexByte(part, '/'); i >= 0 {
			n, err := strconv.Atoi(part[i+1:])
			if err != nil || n < 1 {
				return "", fmt.Errorf("bad step in %q", part)
			}
			step = n
			part = part[:i]
			if part == "" {
				return "", fmt.Errorf("bad step in %q", field)
			}
		}
		lo, hi := 0, 0
		star := false
		switch {
		case part == "*":
			lo, hi, star = min, max, true
		case strings.Contains(part, "-"):
			ab := strings.SplitN(part, "-", 2)
			a, e1 := strconv.Atoi(ab[0])
			b, e2 := strconv.Atoi(ab[1])
			if e1 != nil || e2 != nil {
				return "", fmt.Errorf("bad range in %q", part)
			}
			lo, hi = a, b
		default:
			n, err := strconv.Atoi(part)
			if err != nil {
				return "", fmt.Errorf("bad number in %q", part)
			}
			lo, hi = n, n
		}
		if lo < min || hi > max || lo > hi {
			return "", fmt.Errorf("%q is outside %d to %d", part, min, max)
		}
		if step != 1 && lo == hi {
			return "", fmt.Errorf("a step needs a range or *: %q", field)
		}
		if weekday {
			names, err := weekdayNames(lo, hi, step)
			if err != nil {
				return "", err
			}
			out = append(out, strings.Join(names, ","))
			continue
		}
		text := fmt.Sprintf("%02d", lo)
		if star && step != 1 {
			// A */3 step is every three from the start, written 00/3.
			text += "/" + strconv.Itoa(step)
		} else if lo != hi {
			text += ".." + fmt.Sprintf("%02d", hi)
			if step != 1 {
				text += "/" + strconv.Itoa(step)
			}
		} else if step != 1 {
			text += "/" + strconv.Itoa(step)
		}
		out = append(out, text)
	}
	return strings.Join(out, ","), nil
}

var weekdayName = [...]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

func weekdayNames(lo, hi, step int) ([]string, error) {
	if hi == 7 {
		hi = 0
	}
	if lo > hi {
		if lo > 7 || hi > 6 {
			return nil, fmt.Errorf("bad weekday range")
		}
	}
	var out []string
	if lo <= hi {
		for d := lo; d <= hi; d += step {
			out = append(out, weekdayName[d%7])
		}
		return out, nil
	}
	// Fri-Sun and the like: systemd takes one range, so name each day.
	for d := lo; d <= 7; d++ {
		if (d-lo)%step != 0 {
			continue
		}
		out = append(out, weekdayName[d%7])
	}
	return out, nil
}

// --- cron as sets of values ---------------------------------------------------------------------

// Cron is a parsed five-field expression: the values each field allows. A nil set is `*`.
type Cron struct {
	Minute, Hour, Day, Month, Weekday []int
}

// ParseCron reads a five-field expression. Weekday 7 is Sunday, as in cron.
func ParseCron(expr string) (*Cron, error) {
	f := strings.Fields(expr)
	if len(f) != 5 {
		return nil, fmt.Errorf("expected 5 fields, found %d", len(f))
	}
	c := &Cron{}
	var err error
	if c.Minute, err = cronSet(f[0], 0, 59); err != nil {
		return nil, fmt.Errorf("minute: %s", err)
	}
	if c.Hour, err = cronSet(f[1], 0, 23); err != nil {
		return nil, fmt.Errorf("hour: %s", err)
	}
	if c.Day, err = cronSet(f[2], 1, 31); err != nil {
		return nil, fmt.Errorf("day of month: %s", err)
	}
	if c.Month, err = cronSet(f[3], 1, 12); err != nil {
		return nil, fmt.Errorf("month: %s", err)
	}
	if c.Weekday, err = cronSet(f[4], 0, 7); err != nil {
		return nil, fmt.Errorf("weekday: %s", err)
	}
	if c.Weekday != nil {
		seen := map[int]bool{}
		var days []int
		for _, d := range c.Weekday {
			d %= 7
			if !seen[d] {
				seen[d] = true
				days = append(days, d)
			}
		}
		sort.Ints(days)
		c.Weekday = days
	}
	return c, nil
}

// cronSet expands one field. `*` alone is nil, so "any" stays distinct from a full list; this
// matters for the day rule below.
func cronSet(field string, min, max int) ([]int, error) {
	if field == "*" || field == "?" {
		return nil, nil
	}
	seen := map[int]bool{}
	for _, part := range strings.Split(field, ",") {
		if part == "" {
			return nil, fmt.Errorf("empty value")
		}
		step := 1
		if i := strings.IndexByte(part, '/'); i >= 0 {
			n, err := strconv.Atoi(part[i+1:])
			if err != nil || n < 1 {
				return nil, fmt.Errorf("bad step in %q", part)
			}
			step, part = n, part[:i]
		}
		lo, hi := min, max
		switch {
		case part == "*":
		case strings.Contains(part, "-"):
			ab := strings.SplitN(part, "-", 2)
			a, e1 := strconv.Atoi(ab[0])
			b, e2 := strconv.Atoi(ab[1])
			if e1 != nil || e2 != nil {
				return nil, fmt.Errorf("bad range in %q", part)
			}
			lo, hi = a, b
		default:
			n, err := strconv.Atoi(part)
			if err != nil {
				return nil, fmt.Errorf("bad number in %q", part)
			}
			lo, hi = n, n
			if step != 1 {
				hi = max // 5/15 means from 5, every 15
			}
		}
		if lo < min || hi > max || lo > hi {
			return nil, fmt.Errorf("%q is outside %d to %d", part, min, max)
		}
		for v := lo; v <= hi; v += step {
			seen[v] = true
		}
	}
	out := make([]int, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	sort.Ints(out)
	return out, nil
}

func inSet(set []int, v int) bool {
	if set == nil {
		return true
	}
	for _, x := range set {
		if x == v {
			return true
		}
	}
	return false
}

// Next is the first whole minute after t that the expression allows. When both the day of the
// month and the weekday are restricted, either one matching is enough, as in cron.
func (c *Cron) Next(t time.Time) time.Time {
	t = t.Truncate(time.Minute).Add(time.Minute)
	limit := t.Add(366 * 24 * time.Hour * 5)
	for t.Before(limit) {
		if !inSet(c.Month, int(t.Month())) {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location())
			continue
		}
		if !c.dayOK(t) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
			continue
		}
		if !inSet(c.Hour, t.Hour()) {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, t.Location())
			continue
		}
		if !inSet(c.Minute, t.Minute()) {
			t = t.Add(time.Minute)
			continue
		}
		return t
	}
	return time.Time{}
}

func (c *Cron) dayOK(t time.Time) bool {
	dom, dow := inSet(c.Day, t.Day()), inSet(c.Weekday, int(t.Weekday()))
	if c.Day != nil && c.Weekday != nil {
		return dom || dow
	}
	return dom && dow
}
