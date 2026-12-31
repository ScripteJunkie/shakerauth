package server

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// field says where a value is in an app's answer.
type field struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	Pick string `json:"-"`
	Unit string `json:"-"`

	of      string  // the pick of what it's out of
	times   float64 // to get from the app's unit to ours
	label   string  // for a list of objects: the pick of each one's name,
	value   string  // and of its number,
	text    string  // or its text
	private bool
}

// pick finds a value by a path of steps separated by dots: a key, a position, # for how many there are,
// * for all of them, or a condition such as [state=on] or [id^=light.] that keeps those that match.
func pick(v any, path string) any {
	for i, step := range steps(path) {
		switch {
		case step == "#":
			return float64(len(all(v)))
		case step == "*":
			out, rest := []any{}, strings.Join(steps(path)[i+1:], ".")
			for _, x := range all(v) {
				if x = pick(x, rest); x != nil {
					out = append(out, x)
				}
			}
			return out
		case strings.HasPrefix(step, "[") && strings.HasSuffix(step, "]"):
			key, want, _ := strings.Cut(step[1:len(step)-1], "=")
			key, prefix := strings.CutSuffix(key, "^")
			keep := []any{}
			for _, x := range all(v) {
				got := fmt.Sprint(pick(x, key))
				if got == want || prefix && strings.HasPrefix(got, want) {
					keep = append(keep, x)
				}
			}
			v = keep
		default:
			switch at := v.(type) {
			case map[string]any:
				v = at[strings.ReplaceAll(step, "\\", "")]
			case []any:
				n, err := strconv.Atoi(step)
				if err != nil || n < 0 || n >= len(at) {
					return nil
				}
				v = at[n]
			default:
				return nil
			}
		}
	}
	return v
}

// steps splits a path at its dots, except inside brackets and after a backslash.
func steps(path string) []string {
	var out []string
	from, in := 0, false
	for i := 0; i < len(path); i++ {
		switch path[i] {
		case '\\':
			i++
		case '[':
			in = true
		case ']':
			in = false
		case '.':
			if !in {
				out, from = append(out, path[from:i]), i+1
			}
		}
	}
	if from < len(path) {
		out = append(out, path[from:])
	}
	return out
}

// all is what a list or an object holds, objects in the order of their keys.
func all(v any) []any {
	switch v := v.(type) {
	case []any:
		return v
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		out := make([]any, len(keys))
		for i, k := range keys {
			out[i] = v[k]
		}
		return out
	}
	return nil
}

func numeric(v any) (float64, bool) {
	switch v := v.(type) {
	case float64:
		return v, true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return n, err == nil && !strings.ContainsAny(v, "xXnN") // not NaN, Inf or hex
	}
	return 0, false
}

const most = 24 // items in a list

func (f field) metric(answer any) (metric, bool) {
	m := metric{ID: f.ID, Name: f.Name, Unit: f.Unit, private: f.private}
	scale := cmp.Or(f.times, 1)
	v := pick(answer, f.Pick)
	if f.label != "" {
		m.Type, m.Items = "list", []item{}
		for _, x := range all(v) {
			if len(m.Items) == most {
				break
			}
			it := item{Name: short(pick(x, f.label))}
			if n, ok := numeric(pick(x, f.value)); ok && f.value != "" {
				n *= scale
				it.Value = &n
			}
			if f.text != "" {
				it.Text = short(pick(x, f.text))
			}
			if it.Name != "" {
				m.Items = append(m.Items, it)
			}
		}
		return m, v != nil
	}
	if n, ok := numeric(v); ok {
		m.Type, m.Value = "number", n*scale
		if f.of != "" {
			m.Of, _ = numeric(pick(answer, f.of))
		}
		return m, true
	}
	switch v := v.(type) {
	case bool:
		m.Type, m.Text = "text", map[bool]string{true: "On", false: "Off"}[v]
	case string:
		m.Type, m.Text = "text", short(v)
	case []any:
		var numbers []float64
		sum := 0.0
		for _, x := range v {
			if n, ok := numeric(x); ok {
				numbers, sum = append(numbers, n*scale), sum+n*scale
			}
		}
		switch {
		case len(numbers) == len(v) && strings.Contains(f.Pick, "*") && !strings.HasSuffix(f.ID, "-over-time"):
			m.Type, m.Value = "number", sum // a value from each of them, added up
		case len(numbers) == len(v) && len(v) > 1:
			m.Type, m.Points = "series", numbers[max(0, len(numbers)-120):]
		default:
			m.Type, m.Items = "list", []item{}
			for _, x := range v[:min(len(v), most)] {
				if o, ok := x.(map[string]any); ok {
					x = cmp.Or(short(o["name"]), short(o["title"]), short(o["id"]))
				}
				if n := short(x); n != "" {
					m.Items = append(m.Items, item{Name: n})
				}
			}
		}
	default:
		return m, false
	}
	return m, true
}

func short(v any) string {
	if v == nil {
		return ""
	}
	if n, ok := v.(float64); ok {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	r := []rune(fmt.Sprint(v))
	return string(r[:min(len(r), 200)])
}
