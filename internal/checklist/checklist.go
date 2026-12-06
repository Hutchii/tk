// Package checklist reads the boxes of a task or of the list file a task points
// to, so `tk status` prints the same view whichever chat or repo asks.
package checklist

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

type State string

const (
	Open   State = "open"
	Done   State = "done"
	Later  State = "later"
	Closed State = "closed"
	// Waiting: nothing to do until a date comes or someone else acts, so it
	// never reads as the owner's work (owner, 2026-11-29).
	Waiting State = "waiting"
)

// Order is how counts print, most useful first.
var Order = []State{Done, Open, Waiting, Later, Closed}

var Marks = map[State]string{Done: "✅", Open: "⬜", Waiting: "⏳", Later: "⏸️", Closed: "✖️"}

type Item struct {
	State State  `json:"state"`
	Text  string `json:"text"`
	// Sub is a box indented under an item: printed, not counted, so a
	// phase's own steps never inflate the totals.
	Sub bool `json:"sub,omitempty"`
	// Line is the item's 0-based line in the parsed text, so Set can change
	// that line alone.
	Line int `json:"-"`
	// Num is the marker of a numbered list item ("2" in "2. [ ]").
	Num string `json:"-"`
}

type Section struct {
	Title string        `json:"title"`
	Items []Item        `json:"items"`
	Count map[State]int `json:"count"`
}

type Doc struct {
	// Notes are the Next / Waiting lines before the first heading.
	Notes    []string      `json:"notes,omitempty"`
	Sections []Section     `json:"sections"`
	Total    map[State]int `json:"total"`
}

var box = regexp.MustCompile(`^(\s*)(?:[-*+]|(\d+)\.) \[([ xX>~\-])\](?: (.*))?$`)
var fence = regexp.MustCompile("^\\s*(`{3,}|~{3,})")
var heading = regexp.MustCompile(`^#{2,3} (.+)$`)
var note = regexp.MustCompile(`^(Next|Waiting)[^:]{0,20}:`)

func stateOf(c string) State {
	switch c {
	case "x", "X":
		return Done
	case ">":
		return Later
	case "-":
		return Closed
	case "~":
		return Waiting
	}
	return Open
}

// Parse reads markdown. `##` and `###` headings start sections; a box before
// any heading goes in an untitled section. Sections without boxes are left
// out: they are notes, not work. Fenced code is skipped, so a box shown as an
// example in a skill or plan is not counted.
func Parse(text string) Doc {
	d := Doc{Total: map[State]int{}}
	cur := Section{Count: map[State]int{}}
	seenHeading, inNote := false, false
	fenceMark := ""
	flush := func() {
		if len(cur.Items) > 0 {
			d.Sections = append(d.Sections, cur)
		}
	}
	for n, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		// A fence closes only on the same character, at least as long, so a
		// ``` line inside a ```` or ~~~ fence does not end it.
		if m := fence.FindStringSubmatch(line); m != nil {
			switch {
			case fenceMark == "":
				fenceMark = m[1]
			case m[1][0] == fenceMark[0] && len(m[1]) >= len(fenceMark):
				fenceMark = ""
			}
			continue
		}
		if fenceMark != "" {
			continue
		}
		if m := heading.FindStringSubmatch(line); m != nil {
			inNote = false
			flush()
			cur = Section{Title: strings.TrimSpace(m[1]), Count: map[State]int{}}
			seenHeading = true
			continue
		}
		if m := box.FindStringSubmatch(line); m != nil {
			inNote = false
			it := Item{State: stateOf(m[3]), Text: strings.TrimSpace(m[4]), Sub: len(m[1]) > 0, Line: n, Num: m[2]}
			cur.Items = append(cur.Items, it)
			if !it.Sub {
				cur.Count[it.State]++
				d.Total[it.State]++
			}
			continue
		}
		if !seenHeading && note.MatchString(line) {
			d.Notes = append(d.Notes, strings.TrimSpace(line))
			inNote = true
			continue
		}
		// Plain bullets or indented lines right under a Next/Waiting line are
		// its content; a blank line ends the note.
		if inNote && strings.TrimSpace(line) != "" && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "- ")) {
			d.Notes = append(d.Notes, "  "+strings.TrimSpace(line))
			continue
		}
		inNote = false
	}
	flush()
	return d
}

// Counts prints "1 ✅  12 ⬜  1 ⏸️", leaving out states with none.
func Counts(c map[State]int) string {
	var parts []string
	for _, s := range Order {
		if n := c[s]; n > 0 {
			parts = append(parts, strconv.Itoa(n)+" "+Marks[s])
		}
	}
	if len(parts) == 0 {
		return "no items"
	}
	return strings.Join(parts, "  ")
}

// ListPath is the file named on a `List:` line of a task body, if any.
func ListPath(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "List:"); ok {
			// A note after the path ("List: /x.md (the one list...)") is not
			// part of it.
			v, _, _ = strings.Cut(strings.TrimSpace(v), " (")
			return strings.TrimSpace(v)
		}
	}
	return ""
}

var taskID = regexp.MustCompile(`\b1[a-z0-9]{5}\b`)
var lead = regexp.MustCompile(`^\**(1[a-z0-9]{5})\b`)
var was = regexp.MustCompile(`\(was ([^)]*)\)`)

// TaskIDs are the tk tasks an item stands for: the id the line starts with
// (bold or not), and the ids in a "(was 1abc12, 1def34)" note, which is how a
// merged task is named. Ids only mentioned elsewhere in the text ("belongs to
// tk 1xyz") are not the item's, so they are not checked. tk ids are six
// characters starting with 1 and hold a letter, which keeps years and commit
// hashes out.
func TaskIDs(text string) []string {
	var ids []string
	add := func(s string) {
		if strings.ContainsAny(s, "abcdefghijklmnopqrstuvwxyz") {
			ids = append(ids, s)
		}
	}
	if m := lead.FindStringSubmatch(text); m != nil {
		add(m[1])
	}
	for _, m := range was.FindAllStringSubmatch(text, -1) {
		for _, id := range taskID.FindAllString(m[1], -1) {
			add(id)
		}
	}
	return ids
}

var noteDate = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)

// A note may hold one level of brackets ("fix parser (tk 1abc12)"), so a later tick still replaces it.
var setNote = regexp.MustCompile(` \((\d{4}-\d{2}-\d{2}(, (?:[^()]|\([^()]*\))*)?|(waiting|later|closed): (?:[^()]|\([^()]*\))*, \d{4}-\d{2}-\d{2})\)\s*$`)

// Marks in the file, per state.
var boxChar = map[State]string{Open: " ", Done: "x", Waiting: "~", Later: ">", Closed: "-"}

// Find picks the one item a selector names: first the items whose leading word
// (bold or not, "4", "L12", "1abc12") equals it, else the items whose text
// contains it. None or several is an error that lists the items, so a wrong
// guess never ticks the wrong box.
func Find(d Doc, sel string) (Item, error) {
	// A blank or punctuation-only selector (an empty shell variable, `*`) would match items as text.
	if !strings.ContainsFunc(sel, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return Item{}, fmt.Errorf("no item given: name it by its first word, e.g. 4 or A3")
	}
	var all, exact, text []Item
	for _, sec := range d.Sections {
		all = append(all, sec.Items...)
	}
	for _, it := range all {
		if f := strings.Fields(it.Text); it.Num != "" && it.Num == sel || len(f) > 0 && strings.EqualFold(strings.TrimRight(strings.Trim(f[0], "*"), ".:"), sel) {
			exact = append(exact, it)
		}
		if strings.Contains(strings.ToLower(it.Text), strings.ToLower(sel)) {
			text = append(text, it)
		}
	}
	if len(all) == 0 {
		return Item{}, fmt.Errorf("no boxes found (an item is a line starting \"- [ ]\")")
	}
	pick := exact
	// A bare number names an item by its number only: matched as text it
	// would pick whichever item mentions that digit.
	if _, err := strconv.Atoi(sel); len(pick) == 0 && err != nil {
		pick = text
	}
	if len(pick) == 1 {
		return pick[0], nil
	}
	what := "several items match"
	if len(pick) == 0 {
		what, pick = "no item matches", all
	}
	var names []string
	for i, it := range pick {
		if i == 12 {
			names = append(names, "...")
			break
		}
		r := []rune(it.Text)
		if len(r) > 70 {
			r = append(r[:70], []rune("...")...)
		}
		names = append(names, "  "+string(r))
	}
	return Item{}, fmt.Errorf("%s %q; name one by its first word:\n%s", what, sel, strings.Join(names, "\n"))
}

// Set changes the box on one line to the state and appends a note in the
// skill's shape: done "(day, note)", the others "(waiting: note, day)".
// Every other byte of the text stays as it was.
func Set(text string, line int, st State, note, day string) (string, error) {
	lines := strings.Split(text, "\n")
	if line < 0 || line >= len(lines) {
		return "", fmt.Errorf("line %d is outside the text", line)
	}
	m := box.FindStringSubmatchIndex(lines[line])
	if m == nil {
		return "", fmt.Errorf("line %d is not a box", line)
	}
	if stateOf(lines[line][m[6]:m[7]]) == st {
		return "", fmt.Errorf("the item is already %s", st)
	}
	// A CRLF file keeps its \r at the line end, after the note.
	l, cr := strings.CutSuffix(lines[line][:m[6]]+boxChar[st]+lines[line][m[7]:], "\r")
	// The note an earlier Set wrote goes with the old state, so a line never
	// stacks notes or keeps a done date once reopened.
	// Only a note dated today or earlier is one Set wrote: a later date is the owner's own
	// text ("call Anna (2026-12-10, re: (budget))") and stays.
	l = setNote.ReplaceAllStringFunc(l, func(n string) string {
		if dates := noteDate.FindAllString(n, -1); len(dates) > 0 {
			own := dates[0]
			if !strings.HasPrefix(n, " (") || n[2] < '0' || n[2] > '9' {
				own = dates[len(dates)-1]
			}
			if own > day {
				return n
			}
		}
		return ""
	})
	switch {
	case st == Done && note == "":
		l = strings.TrimRight(l, " ") + " (" + day + ")"
	case st == Done:
		l = strings.TrimRight(l, " ") + " (" + day + ", " + note + ")"
	case st != Open:
		l = strings.TrimRight(l, " ") + " (" + string(st) + ": " + note + ", " + day + ")"
	}
	if cr {
		l += "\r"
	}
	lines[line] = l
	return strings.Join(lines, "\n"), nil
}
