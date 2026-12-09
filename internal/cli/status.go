package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/hutchii/tk/internal/checklist"
	"github.com/hutchii/tk/internal/store"
)

type statusOut struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`
	List  string `json:"list,omitempty"`
	checklist.Doc
	Warnings []string `json:"warnings,omitempty"`
}

// status prints the boxes of a task, or of the file its `List:` line names
// (done and closed ones only in the counts unless all is set),
// so "where are we" reads the same in any repo and any chat. The boxes live in
// one place only; this command never writes.
func status(s *store.Store, t store.Task, asJSON, all bool, w io.Writer) error {
	o := statusOut{ID: t.ID, Title: t.Title, State: taskState(t)}
	text := t.Body
	p, err := listFile(s, t)
	if err != nil {
		return err
	}
	if p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("task %s names list %s on its List: line, which cannot be read: %v", t.ID, p, err)
		}
		o.List, text = p, string(b)
	}
	o.Doc = checklist.Parse(text)
	if o.Sections == nil {
		o.Sections = []checklist.Section{}
	}
	if o.List != "" {
		// The task's own Next/Waiting lines are a second copy of the list's;
		// show them only when the list has none, and say so.
		if own := checklist.Parse(t.Body).Notes; len(o.Notes) == 0 && len(own) > 0 {
			o.Notes = own
			o.Warnings = append(o.Warnings, "Next/Waiting lines are in the task, not the list file: move them to the list")
		}
	}
	o.Warnings = append(o.Warnings, crossCheck(s, t.ID, o.Doc)...)

	if asJSON {
		return writeJSON(w, o)
	}
	fmt.Fprintf(w, "%s  %s  (%s)\n", o.ID, o.Title, o.State)
	if o.List != "" {
		fmt.Fprintf(w, "list: %s\n", o.List)
	}
	notes, hiddenNotes := ownerNotes(o.Notes)
	for _, n := range notes {
		fmt.Fprintln(w, n)
	}
	if len(o.Sections) == 0 {
		fmt.Fprintln(w, "\nno boxes found (an item is a line starting \"- [ ]\")")
	}
	hidden := 0
	for _, sec := range o.Sections {
		title := sec.Title
		if title == "" {
			title = "Items"
		}
		fmt.Fprintf(w, "\n%s   %s\n", title, checklist.Counts(sec.Count))
		for i, it := range sec.Items {
			// Finished items show only in the counts unless --all: the screen
			// is for what is left (owner, 2026-12-06). A finished parent still
			// shows when a step under it is left, so the step keeps its parent.
			if !all && finished(it) && !(!it.Sub && openUnder(sec.Items[i+1:])) {
				if !it.Sub {
					hidden++
				}
				continue
			}
			indent := "  "
			if it.Sub {
				indent = "      "
			}
			fmt.Fprintf(w, "%s%s %s\n", indent, checklist.Marks[it.State], it.Text)
		}
	}
	fmt.Fprintf(w, "\nTotal: %s\n", checklist.Counts(o.Total))
	if hidden > 0 {
		fmt.Fprintf(w, "%d done or closed items hidden: tk status %s --all\n", hidden, o.ID)
	}
	if hiddenNotes > 0 {
		fmt.Fprintf(w, "agent notes hidden: tk show %s\n", o.ID)
	}
	if len(o.Warnings) > 0 {
		fmt.Fprintln(w, "\nWarnings:")
		for _, x := range o.Warnings {
			fmt.Fprintf(w, "  ⚠ %s\n", x)
		}
	}
	return nil
}

// ownerNotes leaves out "Next session:" and "Waiting on owner:", with the
// bullets under them, when the task has any other note. Those two are written
// for the next agent session (paths, baseline commands) and stay in tk show
// and --json; the owner reads the short "Next:" and "Waiting on you:" (owner,
// 2026-12-09). Any other note, such as "Waiting on bfgames:", is kept. A task
// with only the agent notes still prints them. hidden counts dropped lines.
func ownerNotes(notes []string) (out []string, hidden int) {
	agent := func(n string) bool {
		key, _, _ := strings.Cut(n, ":")
		key = strings.ToLower(strings.TrimSpace(key))
		return strings.HasPrefix(key, "next session") || strings.HasPrefix(key, "waiting on owner")
	}
	other := false
	for _, n := range notes {
		other = other || (!strings.HasPrefix(n, " ") && !agent(n))
	}
	if !other {
		return notes, 0
	}
	keep := false
	for _, n := range notes {
		if !strings.HasPrefix(n, " ") {
			keep = !agent(n)
		}
		if keep {
			out = append(out, n)
		} else {
			hidden++
		}
	}
	return out, hidden
}

func finished(it checklist.Item) bool {
	return it.State == checklist.Done || it.State == checklist.Closed
}

// openUnder reports whether a sub-item right after a parent is still left.
func openUnder(rest []checklist.Item) bool {
	for _, it := range rest {
		if !it.Sub {
			return false
		}
		if !finished(it) {
			return true
		}
	}
	return false
}

// listFile is the absolute path on the task's `List:` line, or "" when the
// boxes are in the task itself.
func listFile(s *store.Store, t store.Task) (string, error) {
	p := checklist.ListPath(t.Body)
	if p == "" {
		return "", nil
	}
	abs := taskPath(s, t, p)
	if abs == "" {
		return "", fmt.Errorf("task %s: List: %s is not an absolute path and project %s has no repo", t.ID, p, t.Project)
	}
	return abs, nil
}

// taskPath makes a path from a task's description absolute: ~/ is the home
// folder and a relative path is relative to the task's repo, never the shell's
// folder, so the answer is the same wherever tk runs. "" when it is relative
// and the project has no repo.
func taskPath(s *store.Store, t store.Task, p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, rest)
		}
	}
	if filepath.IsAbs(p) {
		return p
	}
	repo := s.RepoPath(t.Project)
	if repo == "" {
		return ""
	}
	return filepath.Join(repo, p)
}

func taskState(t store.Task) string {
	switch {
	case t.Closed != "":
		return "closed " + t.DoneAt + ": " + t.Closed
	case t.Done():
		return "done " + t.DoneAt
	case t.Planned == "":
		return "open, no day planned"
	}
	return "open, planned " + t.Planned
}

// crossCheck flags an item whose named tk task disagrees with its box: an open
// item whose task tk shows done is the 28.11 case (1hh81r), where tk claimed
// finished work that was only merged.
func crossCheck(s *store.Store, self string, d checklist.Doc) []string {
	var warns []string
	seen := map[string]bool{}
	for _, sec := range d.Sections {
		for _, it := range sec.Items {
			if it.Sub {
				continue
			}
			for _, id := range checklist.TaskIDs(it.Text) {
				if id == self || seen[id+string(it.State)] {
					continue
				}
				seen[id+string(it.State)] = true
				t, err := s.Get(id)
				if err != nil || t.ID != id {
					continue
				}
				short := it.Text
				if r := []rune(short); len(r) > 60 {
					short = string(r[:60]) + "..."
				}
				switch {
				case (it.State == checklist.Open || it.State == checklist.Later || it.State == checklist.Waiting) && t.Done() && t.Closed == "":
					warns = append(warns, fmt.Sprintf("%s is done in tk but its item is %s: %q (close it: tk close %s \"merged into %s\", or tick the item)", id, it.State, short, id, self))
				case it.State == checklist.Done && !t.Done():
					warns = append(warns, fmt.Sprintf("%s is open in tk but its item is done: %q", id, short))
				case it.State == checklist.Closed && !t.Done():
					warns = append(warns, fmt.Sprintf("%s is open in tk but its item is closed: %q (tk close %s \"<why>\")", id, short, id))
				}
			}
		}
	}
	return warns
}
