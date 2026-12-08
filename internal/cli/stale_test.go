package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStale(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TK_DIR", filepath.Join(dir, "tasks"))

	finished := addTask(t, "All ticked", "- [x] 1 one\n- [-] 2 dropped (closed: no, 2026-12-01)\n")
	addTask(t, "Still open", "- [x] 1 one\n- [ ] 2 two\n")
	addTask(t, "Waits on someone", "- [x] 1 one\n- [~] 2 two (waiting: client, 2026-12-01)\n")
	addTask(t, "No boxes", "just text\n")

	list := filepath.Join(dir, "list.md")
	write(t, list, "## A\n- [x] A1 one\n  - [x] sub step\n")
	addTask(t, "Step left under a ticked item", "- [x] 1 one\n  - [ ] step\n")
	listDone := addTask(t, "List all ticked", "List: "+list+"\n")

	plan := filepath.Join(dir, "plan.md")
	write(t, plan, "status: open\n")
	left := addTask(t, "Plan left", "Plan: "+plan+"\n- [x] 1 one\n")
	run(t, "", "done", left)
	gone := addTask(t, "Plan deleted", "Plan: "+filepath.Join(dir, "missing.md")+"\n")
	run(t, "", "done", gone)

	addTask(t, "Later on purpose", "- [x] 1 one\n- [>] 2 two (later: next month, 2026-12-01)\n")
	shared := filepath.Join(dir, "shared.md")
	write(t, shared, "x")
	sharedDone := addTask(t, "Shared plan, done half", "Plan: "+shared+"\n")
	run(t, "", "done", sharedDone)
	addTask(t, "Shared plan, open half", "- [ ] 1 one\nPlan: "+shared+"\n")
	noted := filepath.Join(dir, "noted.md")
	write(t, noted, "x")
	notedDone := addTask(t, "Plan line with a note", "Plan: "+noted+" in some repo.\n")
	run(t, "", "done", notedDone)
	second := filepath.Join(dir, "second.md")
	write(t, second, "x")
	secondDone := addTask(t, "Second plan in a bullet", "Plan: "+filepath.Join(dir, "missing2.md")+"\n- Plan: "+second+"\n")
	run(t, "", "done", secondDone)
	folder := addTask(t, "Plan is a folder", "Plan: "+dir+"\n")
	run(t, "", "done", folder)

	if _, err := run(t, "", "add", "Carried", "-p", "demo", "--plan", "-5"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "", "add", "Slipped", "-p", "demo", "--plan", "-10"); err != nil {
		t.Fatal(err)
	}

	out, err := run(t, "", "stale")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"demo: 10 open",
		"finished but open: " + finished + " " + listDone,
		"plan left after close: " + left + " " + notedDone + " " + secondDone,
		"carried: 1 (oldest 5 days)",
		"dropped to backlog after 7 days: 1",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
	for _, id := range []string{gone, sharedDone, folder} {
		if strings.Contains(out, id) {
			t.Fatalf("%s flagged (plan gone, still used by an open task, or a folder):\n%s", id, out)
		}
	}

	if out, _ := run(t, "", "list", "-p", "demo"); !strings.Contains(out, "backlog, slipped from") {
		t.Fatalf("list does not mark the slipped task:\n%s", out)
	}

	out, _ = run(t, "", "stale", "--json")
	var got []struct {
		Project  string   `json:"project"`
		Open     int      `json:"open"`
		Finished []string `json:"finished_open"`
		PlanLeft []string `json:"plan_left"`
		Carried  int      `json:"carried"`
		Oldest   int      `json:"oldest_carried_days"`
		Slipped  int      `json:"slipped"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 1 {
		t.Fatalf("json: %v %q", err, out)
	}
	if g := got[0]; g.Project != "demo" || g.Open != 10 || len(g.Finished) != 2 || len(g.PlanLeft) != 3 || g.Carried != 1 || g.Oldest != 5 || g.Slipped != 1 {
		t.Fatalf("json values: %+v", g)
	}

	out, _ = run(t, "", "stale", "-p", " Demo ", "--line")
	if lines := strings.Split(strings.TrimSpace(out), "\n"); len(lines) != 1 || !strings.HasPrefix(lines[0], "tk demo: 10 open") {
		t.Fatalf("--line: %q", out)
	}
}

func write(t *testing.T, p, text string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStaleLineEmptyWhenClean(t *testing.T) {
	t.Setenv("TK_DIR", t.TempDir())
	addTask(t, "Open work", "- [ ] 1 one\n")
	out, err := run(t, "", "stale", "-p", "demo", "--line")
	if err != nil || out != "" {
		t.Fatalf("clean project printed %q (%v)", out, err)
	}
	out, err = run(t, "", "stale", "-p", "nosuch", "--line")
	if err != nil || out != "" {
		t.Fatalf("unknown project printed %q (%v)", out, err)
	}
	if _, err := run(t, "", "stale", "--line"); err == nil {
		t.Fatal("--line without -p accepted")
	}
}

func TestStaleLineCapsIDs(t *testing.T) {
	o := staleOut{Project: "p", Open: 7, Finished: []string{"1a", "1b", "1c", "1d", "1e", "1f", "1g"}}
	if got, want := describe(o, 5), "p: 7 open; finished but open: 1a 1b 1c 1d 1e +2 more"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := describe(o, 0); !strings.HasSuffix(got, "1f 1g") {
		t.Fatalf("full listing cut: %q", got)
	}
}
