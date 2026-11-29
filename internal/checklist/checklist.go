// Package checklist reads the boxes of a task or of the list file a task points
// to, so `tk status` prints the same view whichever chat or repo asks.
package checklist

import (
	"regexp"
	"strconv"
	"strings"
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

var box = regexp.MustCompile(`^(\s*)(?:[-*+]|\d+\.) \[([ xX>~\-])\](?: (.*))?$`)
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
	for _, line := range strings.Split(text, "\n") {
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
			it := Item{State: stateOf(m[2]), Text: strings.TrimSpace(m[3]), Sub: len(m[1]) > 0}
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
