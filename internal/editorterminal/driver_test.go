package editorterminal

import (
	"context"
	"errors"
	"testing"

	"github.com/pders01/sp/internal/editorcore"
	"github.com/pders01/sp/internal/editorsandbox"
)

type forbiddenDriver struct{ called *bool }

func (d forbiddenDriver) OpenProtected(context.Context, editorcore.Options, string) (editorcore.UI, error) {
	*d.called = true
	return nil, editorcore.ErrUnsupported
}

func TestProtectedTerminalRejectsBeforeTTYManagerOrEitherFactory(t *testing.T) {
	called := false
	options := Options{Driver: forbiddenDriver{called: &called}, InMemory: func(context.Context, editorcore.Options, string) (editorcore.UI, error) {
		called = true
		return nil, editorcore.ErrUnsupported
	}}
	report, err := Run(context.Background(), options)
	if !errors.Is(err, editorsandbox.ErrUnavailable) || called || report.Editor != nil || report.PendingInput || !report.Outcome.Closed {
		t.Fatal("protected terminal touched a driver/TTY or used an unconfined fallback")
	}
}

func TestInMemoryRequiresOneExplicitFactoryAndNoNativeDriver(t *testing.T) {
	called := false
	driver := forbiddenDriver{called: &called}
	open := func(context.Context, editorcore.Options, string) (editorcore.UI, error) {
		called = true
		return nil, editorcore.ErrUnsupported
	}
	for _, options := range []Options{{}, {Driver: driver}, {InMemory: open, Driver: driver}} {
		if _, err := RunInMemory(context.Background(), options); !errors.Is(err, ErrRetained) || called {
			t.Fatal("missing or ambiguous in-memory selection reached a driver or terminal")
		}
	}
}
