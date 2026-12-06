package checklist

import (
	"reflect"
	"strings"
	"testing"
)

const list = "status: open\n" +
	"Next: C14 New Year window\n" +
	"Waiting on you: C14\n" +
	"Some intro text\n" +
	"## A. Faults\n" +
	"- [x] A1 Chopin page (28.11, 1426d36ef)\n" +
	"  detail line, not an item\n" +
	"- [ ] A2 Festival end time\n" +
	"  - [x] sub step\n" +
	"- [>] A3 Prices (later: waits on 9.12)\n" +
	"- [-] A4 Old idea (closed: dropped 28.11)\n" +
	"- [~] A5 Bing read (waiting: 5.12)\n" +
	"Next: inside a section is not a note\n" +
	"## How items are checked\n" +
	"```\n- [ ] example in a fence\n```\n" +
	"just text\n" +
	"### C. Decisions\n" +
	"* [X] C5 One page per date\n"

func TestParseStatesSectionsAndNotes(t *testing.T) {
	d := Parse(list)
	if !reflect.DeepEqual(d.Notes, []string{"Next: C14 New Year window", "Waiting on you: C14"}) {
		t.Fatalf("notes %q", d.Notes)
	}
	if len(d.Sections) != 2 || d.Sections[0].Title != "A. Faults" || d.Sections[1].Title != "C. Decisions" {
		t.Fatalf("sections %+v", d.Sections)
	}
	a := d.Sections[0]
	want := map[State]int{Done: 1, Open: 1, Waiting: 1, Later: 1, Closed: 1}
	if !reflect.DeepEqual(a.Count, want) {
		t.Fatalf("A count %v", a.Count)
	}
	if len(a.Items) != 6 || a.Items[5].State != Waiting || !a.Items[2].Sub || a.Items[2].State != Done {
		t.Fatalf("sub step not kept as a sub item: %+v", a.Items)
	}
	if d.Total[Done] != 2 || d.Total[Open] != 1 {
		t.Fatalf("total %v (fenced example or sub step counted?)", d.Total)
	}
	if got := Counts(a.Count); got != "1 ✅  1 ⬜  1 ⏳  1 ⏸️  1 ✖️" {
		t.Fatalf("counts %q", got)
	}
}

func TestBoxesBeforeAnyHeadingAndEmpty(t *testing.T) {
	d := Parse("Plan: x\nPhases:\n- [x] 1 one\n- [ ] 2 two\nNext session: start 2\n")
	if len(d.Sections) != 1 || d.Sections[0].Title != "" || d.Total[Done] != 1 || d.Total[Open] != 1 {
		t.Fatalf("%+v", d)
	}
	if len(d.Notes) != 1 || d.Notes[0] != "Next session: start 2" {
		t.Fatalf("notes %q", d.Notes)
	}
	if e := Parse("no boxes here"); len(e.Sections) != 0 || Counts(e.Total) != "no items" {
		t.Fatalf("%+v", e)
	}
}

func TestListPathAndTaskIDs(t *testing.T) {
	if p := ListPath("Goal: x\nList: /a/b.md \n"); p != "/a/b.md" {
		t.Fatalf("list %q", p)
	}
	if p := ListPath("Plan: /a/b.md"); p != "" {
		t.Fatalf("a Plan: line is not a list: %q", p)
	}
	got := TaskIDs("**1hh81r** text, belongs to tk 1icg7s; commit 1426d36ef (was 1g4olm, 1gqsqp phase 4, 123456)")
	if !reflect.DeepEqual(got, []string{"1hh81r", "1g4olm", "1gqsqp"}) {
		t.Fatalf("ids %q", got)
	}
}

func TestReviewCases(t *testing.T) {
	// 1ika76's real line: a note after the path.
	if p := ListPath("List: /a/alerts-one-list.md (the one alerts list: everything)"); p != "/a/alerts-one-list.md" {
		t.Fatalf("list %q", p)
	}
	d := Parse("Waiting on you:\n- A3 pick the hero copy\n- C2 approve\n\nintro\n" +
		"## A\n~~~md\n- [ ] A9 example\n```\n- [ ] still fenced\n~~~\n" +
		"````\n```\n- [ ] inside a 4-tick fence\n````\n" +
		"1. [ ] B2 numbered\n- [x]\n+ [>] plus bullet\n")
	if len(d.Notes) != 3 || d.Notes[1] != "  - A3 pick the hero copy" {
		t.Fatalf("notes %q", d.Notes)
	}
	if d.Total[Open] != 1 || d.Total[Done] != 1 || d.Total[Later] != 1 {
		t.Fatalf("total %v", d.Total)
	}
}

func TestFindAndSetReviewCases(t *testing.T) {
	// A bare number names a numbered item by its number, never by a digit in
	// another item's text.
	d := Parse("## A\n1. [ ] first\n2. [ ] second\n3. [ ] bump to v2\n")
	if it, err := Find(d, "2"); err != nil || it.Text != "second" {
		t.Fatalf("Find 2 = %q, %v", it.Text, err)
	}
	if _, err := Find(Parse("- [ ] bump to v2\n"), "2"); err == nil {
		t.Fatal("bare number matched text")
	}
	// CRLF keeps \r at the end of the line, after the note.
	got, err := Set("- [ ] foo\r\n- [ ] bar\r\n", 0, Done, "n", "2026-12-06")
	if err != nil || got != "- [x] foo (2026-12-06, n)\r\n- [ ] bar\r\n" {
		t.Fatalf("CRLF: %q %v", got, err)
	}
	// A second tick to the same state is refused, not a second note.
	if _, err := Set("- [x] foo (2026-12-01, a)", 0, Done, "a", "2026-12-06"); err == nil {
		t.Fatal("same state accepted")
	}
}

func TestRangeReviewCases(t *testing.T) {
	// A state change replaces the note Set wrote, never stacks a second.
	got, _ := Set("- [ ] a", 0, Done, "n1", "2026-12-06")
	got, _ = Set(got, 0, Open, "", "2026-12-07")
	if got != "- [ ] a" {
		t.Fatalf("reopen kept the note: %q", got)
	}
	got, _ = Set(got, 0, Waiting, "client", "2026-12-07")
	got, _ = Set(got, 0, Done, "", "2026-12-08")
	if got != "- [x] a (2026-12-08)" {
		t.Fatalf("notes stacked: %q", got)
	}
	// A hand-written note in another shape stays.
	if got, _ = Set("- [x] a (28.11, 1426d36ef)", 0, Open, "", "2026-12-06"); got != "- [ ] a (28.11, 1426d36ef)" {
		t.Fatalf("hand note lost: %q", got)
	}
	// A number no item carries says so, not "several match".
	_, err := Find(Parse("1. [ ] first\n2. [ ] second mentions 3\n"), "3")
	if err == nil || !strings.Contains(err.Error(), "no item matches") {
		t.Fatalf("Find 3: %v", err)
	}
	if _, err := Find(Parse("no boxes"), "1"); err == nil || !strings.Contains(err.Error(), "no boxes") {
		t.Fatalf("empty: %v", err)
	}
	// CRLF: an empty box still parses.
	if d := Parse("## A\r\n- [ ]\r\n- [ ] two\r\n"); d.Total[Open] != 2 {
		t.Fatalf("CRLF empty box: %+v", d.Total)
	}
}
