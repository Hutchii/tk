package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/hutchii/tk/internal/checklist"
	"github.com/hutchii/tk/internal/store"
)

var stateWords = map[string]checklist.State{
	"done": checklist.Done, "open": checklist.Open, "wait": checklist.Waiting,
	"later": checklist.Later, "close": checklist.Closed,
}

// check sets one box, in the task or in the file its `List:` line names,
// so a tick never means rewriting a whole description by hand.
func check(s *store.Store, pos []string, today string, w io.Writer) error {
	if len(pos) < 3 {
		return errors.New(`usage: tk check <id> <item> done|open|wait|later|close [note], e.g. tk check 1abc12 4 done "abc123, 13/13"`)
	}
	st, ok := stateWords[pos[2]]
	if !ok {
		return fmt.Errorf("state %q: use done, open, wait, later or close", pos[2])
	}
	// One line: a new line in the note would start a box of its own in the file. Only line
	// breaks are replaced, so non-breaking spaces stay as typed.
	note := strings.TrimSpace(strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\u2028", " ", "\u2029", " ", "\u0085", " ").Replace(strings.Join(pos[3:], " ")))
	if note == "" && (st == checklist.Waiting || st == checklist.Later || st == checklist.Closed) {
		// The skill's shape: these say on what or why, or the box reads as
		// unexplained.
		return fmt.Errorf("%s needs a note: on what it waits, or why", pos[2])
	}
	// A later tick finds this note by its brackets, so they must pair, one level deep.
	if depth, ok := 0, true; note != "" {
		for _, r := range note {
			if r == '(' {
				depth++
			} else if r == ')' {
				depth--
			}
			ok = ok && depth >= 0 && depth <= 1
		}
		if !ok || depth != 0 {
			return errors.New("the note's round brackets must pair, one level deep: a later tick could not replace it")
		}
	}
	if note != "" && st == checklist.Open {
		return errors.New("open takes no note: the box goes back to open work")
	}
	t, err := s.Get(pos[0])
	if err != nil {
		return err
	}
	list, err := listFile(s, t)
	if err != nil {
		return err
	}
	var item checklist.Item
	change := func(text string) (string, error) {
		it, err := checklist.Find(checklist.Parse(text), pos[1])
		if err != nil {
			return "", err
		}
		item = it
		return checklist.Set(text, it.Line, st, note, today)
	}
	var after string
	if list != "" {
		if err = s.WithLock(func() (err error) {
			after, err = writeList(list, change)
			return err
		}); err != nil {
			return err
		}
	} else {
		if t, err = s.Update(t.ID, func(t *store.Task) error {
			b, err := change(t.Body)
			t.Body, after = b, b
			return err
		}); err != nil {
			return err
		}
	}
	d := checklist.Parse(after)
	for _, sec := range d.Sections {
		for _, it := range sec.Items {
			if it.Line == item.Line {
				fmt.Fprintf(w, "%s  %s %s\n", t.ID, checklist.Marks[it.State], it.Text)
			}
		}
	}
	fmt.Fprintf(w, "Total: %s\n", checklist.Counts(d.Total))
	left := d.Total[checklist.Open] + d.Total[checklist.Waiting] + d.Total[checklist.Later]
	if left == 0 && d.Total[checklist.Done]+d.Total[checklist.Closed] > 0 && !t.Done() {
		fmt.Fprintf(w, "Every item is done or closed: if the task is finished, tk done %s\n", t.ID)
	}
	for _, l := range strings.Split(t.Body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "Slack:") {
			fmt.Fprintf(w, "This task is on a Slack list: ask the owner whether to update it (~/.claude/scripts/tk-slack.py sync %s)\n", t.ID)
			break
		}
	}
	return nil
}

// writeList changes a list file in place: a temp file renamed over it, so a
// reader never sees half a file, keeping its mode and a link's target.
func writeList(p string, change func(string) (string, error)) (string, error) {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", fmt.Errorf("list %s cannot be read: %v", p, err)
	}
	after, err := change(string(b))
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tk-check-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err = tmp.WriteString(after); err == nil {
		err = tmp.Sync()
	}
	if err == nil {
		err = tmp.Close()
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), fi.Mode().Perm())
	}
	if err == nil {
		err = os.Rename(tmp.Name(), p)
	}
	return after, err
}
