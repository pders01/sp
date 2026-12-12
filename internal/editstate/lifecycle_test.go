package editstate

import (
	"errors"
	"fmt"
	"testing"

	"github.com/pders01/sp/internal/scratchpad"
)

func TestSaveTransitions(t *testing.T) {
	const original, draft = "original\r\n", "\tdraft 笔记\r\n\n"
	uncertain := fmt.Errorf("sync: %w", scratchpad.ErrDurabilityUnconfirmed)
	conflict := fmt.Errorf("revision: %w", scratchpad.ErrConflict)
	for _, tc := range []struct {
		name string
		err  error
		want Outcome
	}{
		{"confirmed", nil, Saved},
		{"published", uncertain, SavedUnconfirmed},
		{"conflict", conflict, Conflict},
		{"policy", scratchpad.ErrPrivacyPolicyChanged, Rejected},
		{"generation", scratchpad.ErrLocked, Rejected},
		{"diagnostic only", errors.New(uncertain.Error()), Rejected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := Baseline{Text: original}
			calls := 0
			got, err := b.Save(draft, func(before, after string) error {
				calls++
				if before != original || after != draft {
					t.Fatal("publisher did not receive exact reviewed and draft bytes")
				}
				return tc.err
			})
			if got != tc.want || err != tc.err || calls != 1 {
				t.Fatalf("outcome=%v error=%v calls=%d", got, err, calls)
			}
			want := Baseline{Text: original}
			published := tc.want == Saved || tc.want == SavedUnconfirmed
			if published {
				want = Baseline{Text: draft, Unconfirmed: tc.want == SavedUnconfirmed}
			}
			if got.Published() != published || b != want || b.Pending(draft) != (tc.want != Saved) {
				t.Fatal("incorrect publication, baseline or recovery requirement")
			}
		})
	}
}

func TestUncertainBaselineSurvivesRejectedRetryAndReview(t *testing.T) {
	b := Baseline{Text: "published", Unconfirmed: true}
	before := b
	got, err := b.Save("newer", func(string, string) error { return scratchpad.ErrConflict })
	if got != Conflict || !errors.Is(err, scratchpad.ErrConflict) || b != before || !b.Pending("published") {
		t.Fatal("a rejected later attempt lost the earlier publication")
	}
	reviewed := b.Reviewed("different")
	if reviewed.Pending("different") || !reviewed.Pending("newer") {
		t.Fatal("uncertainty followed a different reviewed revision")
	}
	b = b.Reviewed("published")
	got, err = b.Save("published", func(original, content string) error {
		if original != "published" || content != original {
			t.Fatal("retry used a superseded baseline")
		}
		return nil
	})
	if err != nil || got != Saved || b.Pending("published") {
		t.Fatal("explicit retry did not confirm the published text")
	}
	if got, err = b.Save("published", nil); err != nil || got != Unchanged || got.Published() {
		t.Fatal("clean no-op attempted publication")
	}
	if got, err = b.Save("changed", nil); err == nil || got != Rejected || !b.Pending("changed") {
		t.Fatal("missing publisher accepted a draft")
	}
}

func TestRecoveryRequiresPathAndConfirmation(t *testing.T) {
	for _, path := range []string{"", "synthetic.age"} {
		for _, cause := range []error{nil, scratchpad.ErrDurabilityUnconfirmed, scratchpad.ErrLocked} {
			receipt, err := Recovery(path, cause)
			wantErr := cause
			if path == "" && cause == nil {
				wantErr = ErrRecoveryReceipt
			}
			if receipt.Path != path || receipt.Durable != (wantErr == nil) || err != wantErr {
				t.Fatal("recovery lost a path, hid an error or incorrectly authorized release")
			}
		}
	}
}
