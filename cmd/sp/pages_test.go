package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pders01/sp/internal/scratchpad"
)

func runPages(t *testing.T, mgr *scratchpad.Manager, args ...string) (string, error) {
	t.Helper()
	cmd := newRootCommand(func() (*scratchpad.Manager, error) { return mgr, nil })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestOnePageAcrossCommandsAndHumanEdits(t *testing.T) {
	mgr := testManager(t)
	const date = "2026-03-26"
	note := &scratchpad.Scratchpad{Date: date, Content: "Plan\n\n### Work\n\n- human\n", AppliedTemplates: []string{"plan"}}
	if err := mgr.Save(note); err != nil {
		t.Fatal(err)
	}
	result, err := runPages(t, mgr, "append", date, "--section", "Work", "--source", "build", "--json", "--", "human", "agent", "agent")
	var added scratchpad.AppendResult
	if err != nil || json.Unmarshal([]byte(result), &added) != nil || strings.Join(added.Added, ",") != "agent" || strings.Join(added.Duplicates, ",") != "human,agent" {
		t.Fatalf("append: %s %v", result, err)
	}
	current, err := mgr.GetByDate(date)
	if err != nil || current.Content != note.Content+"- agent\n" || strings.Join(current.AppliedTemplates, ",") != "plan" {
		t.Fatalf("editor input: %+v %v", current, err)
	}
	if err = mgr.Save(note); !errors.Is(err, scratchpad.ErrConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	current.Content = "Human replaced the whole page."
	if err = mgr.Save(current); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"read", "shared"} {
		got, err := runPages(t, mgr, command, date)
		if err != nil || got != current.Content {
			t.Fatalf("%s: %q %v", command, got, err)
		}
	}
}

func TestLegacySharingRequiresExplicitConsent(t *testing.T) {
	mgr := testManager(t)
	const date = "2026-03-26"
	file := filepath.Join(os.Getenv("SP_CLI_STORAGE"), date+".json")
	original := []byte(`{"date":"2026-03-26","content":"first line\n","created":"2026-03-26T01:00:00Z","applied_templates":["plan"],"agent":{"content":"### Work\n\n- update\n"}}`)
	if err := os.WriteFile(file, original, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"read", date}, {"shared", date, "--json"}, {"append", date, "--section", "Work", "--", "another"}, {"migrate", date}, {"migrate", date, "--share=false"}} {
		if out, err := runPages(t, mgr, args...); err == nil || strings.Contains(out, "first line") {
			t.Fatalf("unexpected legacy access: %v %q %v", args, out, err)
		}
	}
	if after, err := os.ReadFile(file); err != nil || !bytes.Equal(after, original) {
		t.Fatal("legacy file changed without consent")
	}
	var first []byte
	for range 2 {
		if _, err := runPages(t, mgr, "migrate", date, "--share"); err != nil {
			t.Fatal(err)
		}
		page, err := mgr.GetByDate(date)
		if err != nil || page.Content != "first line\n\n### Work\n\n- update\n" || page.Created.Hour() != 1 || strings.Join(page.AppliedTemplates, ",") != "plan" {
			t.Fatalf("migrated page: %+v %v", page, err)
		}
		data, err := os.ReadFile(file)
		if err != nil || bytes.Contains(data, []byte(`"agent":`)) || first != nil && !bytes.Equal(first, data) {
			t.Fatal("split content or unstable migration")
		}
		first = data
	}
}
