package media

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/hearthroom/cli/internal/api"
)

// giveUpAfter is how many uploads in a row may fail for a reason that is not
// the file's own (after their own retries) before a batch stops: by then every
// remaining file would get the same answer.
var giveUpAfter = 10

// errRefused marks a stop that sending the files again would not change.
var errRefused = errors.New("the provider does not accept uploads from this sign-in")

// Batch watches the results of many uploads and says when to stop sending. The
// zero value is ready. It is not safe for concurrent use.
type Batch struct{ streak int }

// Add records one finished upload. A non-nil result ends the batch and says why.
func (b *Batch) Add(err error) error {
	if err == nil {
		b.streak = 0
		return nil
	}
	var e *api.Error
	isAPI := errors.As(err, &e)
	if isAPI && e.Method != http.MethodPut && (e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden) {
		// The provider refused the account or its token, whatever the file is.
		// (A PUT goes to storage, where 403 means one upload link is no longer valid.)
		return fmt.Errorf("%w: %w", errRefused, err)
	}
	if fileAtFault(err) {
		return nil
	}
	b.streak++
	if b.streak < giveUpAfter {
		return nil
	}
	if isAPI && !retryable(context.Background(), err) {
		return fmt.Errorf("%d uploads in a row failed (last: %w)", b.streak, err)
	}
	return fmt.Errorf("the provider is not answering: %d uploads in a row failed (last: %w)", b.streak, err)
}

// fileAtFault reports whether the failure concerns this file alone, so that the
// next one may still succeed: a local read error, or a refused type or size.
func fileAtFault(err error) bool {
	var e *api.Error
	if !errors.As(err, &e) {
		return !retryable(context.Background(), err)
	}
	switch e.Status {
	case http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return true
	case http.StatusBadRequest:
		return e.Code != "quota_bytes_exceeded"
	}
	return false
}
