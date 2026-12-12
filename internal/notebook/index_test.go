package notebook

import (
	"errors"
	"slices"
	"testing"
)

func TestPublicPresenceAndRemoval(t *testing.T) {
	const date = "2026-03-01"
	x := New([]string{date, date, "2026-03-02"})
	dates := x.Dates()
	if !slices.Equal(dates, []string{"2026-03-02", date}) {
		t.Fatalf("dates = %v", dates)
	}
	dates[0] = "mutated"
	x.SetPlaintext(date, "personal")
	x.Inspect(date, PublicPage{Exists: true}, nil)
	if day := x.Day(date); !day.Exists || day.HasPrivate || x.Preview(date) != "" || x.Plaintext(date) != "" {
		t.Fatalf("empty shared record retained personal data: %+v", day)
	}
	x.Inspect(date, PublicPage{}, nil)
	if x.Day(date).Exists || !slices.Equal(x.Dates(), []string{"2026-03-02"}) {
		t.Fatal("absence left a marker or exposed the index to caller mutation")
	}
	x.SetPlaintext(date, "")
	if !x.Day(date).HasPrivate || !x.Day(date).Exists {
		t.Fatal("saved empty note was treated as absent")
	}
}

func TestProtectDropsPersonalDocumentsAndRejectsLateWrites(t *testing.T) {
	const date = "2026-03-01"
	x := New(nil)
	x.Inspect(date, PublicPage{Shared: "update"}, nil)
	x.SetPlaintext(date, "old personal note")
	if x.Preview(date) != "old personal note" || x.Day(date).Shared != "update" {
		t.Fatal("plaintext preview and public data were not independent")
	}
	x.Protect()
	x.SetPlaintext(date, "late personal note")
	x.SetPlaintext("2026-03-02", "late creation")
	x.Published(date)
	if x.Plaintext(date) != "" || x.Preview(date) != "update" || x.Day("2026-03-02").Exists {
		t.Fatal("protected index retained personal text or accepted a late write")
	}
}

func TestIndependentFailuresNeverResurrectStaleText(t *testing.T) {
	const date = "2026-03-01"
	x := New(nil)
	x.SetPlaintext(date, "personal")
	x.Inspect(date, PublicPage{Shared: "old", HasPrivate: true}, nil)
	x.Inspect(date, PublicPage{Shared: "partial"}, errors.New("unreadable"))
	if d := x.Day(date); !d.Exists || d.Shared != "" || d.SharedError == "" || x.Plaintext(date) != "personal" || x.Preview(date) != "" {
		t.Fatalf("failed inspection: %+v", d)
	}
	x.PersonalFailure(date)
	x.Inspect(date, PublicPage{Shared: "fresh", HasPrivate: true}, nil)
	if d := x.Day(date); d.SharedError != "" || d.Shared != "fresh" || d.PersonalError == "" || x.Plaintext(date) != "" {
		t.Fatalf("public success masked personal failure: %+v", d)
	}
	x.SetPlaintext(date, "")
	if x.Preview(date) != "fresh" || x.Plaintext(date) != "" {
		t.Fatal("shared fallback became editable text or failed to recover")
	}
}
