package scratchpad

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestConcurrentSharedAppends(t *testing.T) {
	m := setupTestManager(t)
	note := &Scratchpad{Date: "2024-01-01", Content: "human"}
	if err := m.Save(note); err != nil {
		t.Fatal(err)
	}
	const count = 20
	var wg sync.WaitGroup
	errs := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			writer, managerErr := NewManagerAt(m.storageDir)
			if managerErr != nil {
				errs <- managerErr
				return
			}
			errs <- writer.Append(note.Date, "Concurrent", fmt.Sprintf("agent-%d", i), []string{fmt.Sprintf("item-%d", i), "common"})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	r, err := m.GetByDate(note.Date)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(r.Content, "human") {
		t.Fatal("human text lost")
	}
	if len(r.Contributions) != count || strings.Count(r.Content, "- common\n") != 1 {
		t.Fatalf("concurrent updates lost/duplicated: %+v", r)
	}
	ids := map[string]bool{}
	for _, c := range r.Contributions {
		if ids[c.ID] {
			t.Fatal("duplicate operation id")
		}
		ids[c.ID] = true
	}
	for i := 0; i < count; i++ {
		if strings.Count(r.Content, fmt.Sprintf("- item-%d\n", i)) != 1 {
			t.Fatalf("missing item %d", i)
		}
	}
}

func TestBulletSectionsFencesAndBoundaries(t *testing.T) {
	content := "# Intro\n- one\n\n### Updates\n\n```md\n- one\n### Not a heading\n```\n~~~\n- two\n~~~\n#### Details\n- existing\n\n### Other\n- one\n"
	got, added, err := appendBullets(content, "Updates", []string{"one", "two", "existing", "one"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(added, ",") != "one,two" {
		t.Fatalf("dedup includes fenced/outside bullets: %v", added)
	}
	if !strings.Contains(got, "- one\n- two\n\n### Other") {
		t.Fatalf("wrong boundary:\n%s", got)
	}
	otherIndex := strings.Index(content, "### Other")
	if otherIndex < 0 {
		t.Fatal("fixture is missing the Other heading")
	}
	if !strings.HasPrefix(got, content[:otherIndex]) {
		t.Fatal("append replaced existing content")
	}
	for _, text := range []string{"### Updates\n```\nunclosed", "### Updates\n\n### Updates\n"} {
		if _, _, appendErr := appendBullets(text, "Updates", []string{"one"}); appendErr == nil {
			t.Fatalf("ambiguous Markdown accepted: %q", text)
		}
	}
	got, _, err = appendBullets("### Updates", "Updates", []string{"one"})
	if err != nil || got != "### Updates\n- one\n" {
		t.Fatalf("heading without newline: %q %v", got, err)
	}
	got, added, err = appendBullets("### Updates\n    - one\n", "Updates", []string{"one"})
	if err != nil || len(added) != 1 {
		t.Fatalf("indented code dedup: %q %v", got, err)
	}
}

func TestAppendRejectsInjection(t *testing.T) {
	m := setupTestManager(t)
	for _, bullet := range []string{"", " one", "one ", "one\ntwo", "one\rtwo", "# Heading", "- - nested", "```", "~~~", "one\x00", "one\u2028two"} {
		if err := m.Append("2024-01-01", "Updates", "agent", []string{bullet}); err == nil {
			t.Errorf("accepted bullet %q", bullet)
		}
	}
	for _, section := range []string{"", "# Heading", "Updates\n### Inject", " Updates", "```", "x\tY"} {
		if err := m.Append("2024-01-01", section, "agent", []string{"one"}); err == nil {
			t.Errorf("accepted section %q", section)
		}
	}
	if err := m.Append("../outside", "Updates", "agent", []string{"one"}); err == nil {
		t.Fatal("invalid date accepted")
	}
	if err := m.Append("2024-01-01", "Updates", "bad\nsource", []string{"one"}); err == nil {
		t.Fatal("invalid source accepted")
	}
	if dates, err := m.ListDates(); err != nil || len(dates) != 0 {
		t.Fatalf("rejection created files: %v %v", dates, err)
	}
}
