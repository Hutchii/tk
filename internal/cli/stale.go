package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/hutchii/tk/internal/checklist"
	"github.com/hutchii/tk/internal/store"
)

type staleOut struct {
	Project  string   `json:"project"`
	Open     int      `json:"open"`
	Finished []string `json:"finished_open"`
	PlanLeft []string `json:"plan_left"`
	Carried  int      `json:"carried"`
	Oldest   int      `json:"oldest_carried_days"`
	Slipped  int      `json:"slipped"`
}

func (o staleOut) stale() bool {
	return len(o.Finished) > 0 || len(o.PlanLeft) > 0 || o.Carried > 0
}

// stale counts what nobody closed: open tasks whose boxes are all finished,
// done tasks whose plan file is still in the repo, and tasks carried past
// their day. It only reads; closing stays a step someone takes. Tasks dropped
// to the backlog by the carry limit are counted but do not trigger --line:
// nothing is wrong with them, they wait for a day.
func stale(s *store.Store, project string, asJSON, line bool, today string, w io.Writer) error {
	if line && project == "" {
		return errors.New("--line needs -p <project>")
	}
	project = strings.ToLower(strings.TrimSpace(project))
	tasks, err := s.All()
	if err != nil {
		return err
	}
	// A plan an open task still names is not left behind, even when another
	// task that shared it is done.
	inUse := map[string]bool{}
	for _, t := range tasks {
		if !t.Done() {
			for _, p := range planPaths(s, t) {
				inUse[p] = true
			}
		}
	}
	by := map[string]*staleOut{}
	get := func(p string) *staleOut {
		if by[p] == nil {
			by[p] = &staleOut{Project: p, Finished: []string{}, PlanLeft: []string{}}
		}
		return by[p]
	}
	for _, t := range tasks {
		if project != "" && t.Project != project {
			continue
		}
		if t.Done() {
			for _, p := range planPaths(s, t) {
				if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && !inUse[p] {
					o := get(t.Project)
					o.PlanLeft = append(o.PlanLeft, t.ID)
					break
				}
			}
			continue
		}
		o := get(t.Project)
		o.Open++
		if allFinished(s, t) {
			o.Finished = append(o.Finished, t.ID)
		}
		p := store.Place(t, today)
		if p.Slipped {
			o.Slipped++
		}
		if from := p.CarriedFrom; from != "" {
			o.Carried++
			if d := daysBetween(from, today); d > o.Oldest {
				o.Oldest = d
			}
		}
	}
	var outs []staleOut
	for _, o := range by {
		outs = append(outs, *o)
	}
	sort.Slice(outs, func(i, j int) bool { return outs[i].Project < outs[j].Project })

	if line {
		for _, o := range outs {
			if o.stale() {
				fmt.Fprintln(w, "tk "+describe(o, 5))
			}
		}
		return nil
	}
	if asJSON {
		if outs == nil {
			outs = []staleOut{}
		}
		return writeJSON(w, outs)
	}
	for _, o := range outs {
		fmt.Fprintln(w, describe(o, 0))
	}
	return nil
}

// describe names at most max ids per kind (0 = all), so the chat-start line
// stays one short line however much has piled up.
func describe(o staleOut, max int) string {
	parts := []string{fmt.Sprintf("%s: %d open", o.Project, o.Open)}
	if len(o.Finished) > 0 {
		parts = append(parts, "finished but open: "+ids(o.Finished, max))
	}
	if len(o.PlanLeft) > 0 {
		parts = append(parts, "plan left after close: "+ids(o.PlanLeft, max))
	}
	if o.Carried > 0 {
		parts = append(parts, fmt.Sprintf("carried: %d (oldest %d days)", o.Carried, o.Oldest))
	}
	if o.Slipped > 0 {
		parts = append(parts, fmt.Sprintf("dropped to backlog after %d days: %d", store.CarryDays, o.Slipped))
	}
	return strings.Join(parts, "; ")
}

func ids(list []string, max int) string {
	if max == 0 || len(list) <= max {
		return strings.Join(list, " ")
	}
	return fmt.Sprintf("%s +%d more", strings.Join(list[:max], " "), len(list)-max)
}

// allFinished: at least one top-level box, and every box, steps under an item
// included, done or closed. A waiting or later box keeps the task open on
// purpose. An unreadable List: file counts as not finished.
func allFinished(s *store.Store, t store.Task) bool {
	text := t.Body
	if p, err := listFile(s, t); err != nil {
		return false
	} else if p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			return false
		}
		text = string(b)
	}
	top := 0
	for _, sec := range checklist.Parse(text).Sections {
		for _, it := range sec.Items {
			if !finished(it) {
				return false
			}
			if !it.Sub {
				top++
			}
		}
	}
	return top > 0
}

// planPaths is every absolute path on a "Plan:" line of the task, bulleted or
// not; the path is the first word after the colon, so a note after it ("in
// next-loudspot.") is not part of it.
func planPaths(s *store.Store, t store.Task) []string {
	var out []string
	for _, l := range strings.Split(t.Body, "\n") {
		l = strings.TrimPrefix(strings.TrimSpace(l), "- ")
		v, ok := strings.CutPrefix(l, "Plan:")
		if !ok {
			continue
		}
		f := strings.Fields(v)
		if len(f) == 0 {
			continue
		}
		if p := taskPath(s, t, strings.TrimRight(f[0], ".,;)")); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func daysBetween(a, b string) int {
	ta, err1 := time.ParseInLocation("2006-01-02", a, time.Local)
	tb, err2 := time.ParseInLocation("2006-01-02", b, time.Local)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(tb.Sub(ta).Hours()/24 + 0.5)
}
