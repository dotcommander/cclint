package discovery

import (
	"errors"
	"fmt"
	"sync"
)

// DefaultSourceLimit bounds retained component contents, not temporary reads,
// parsed representations or the process's total resident memory.
const DefaultSourceLimit int64 = 256 << 20

// ErrSourceBudget prevents publication of an incomplete discovery snapshot.
var ErrSourceBudget = errors.New("retained source budget exceeded")

// SourceBudget is shared by the discovery snapshots of a single invocation.
type SourceBudget struct {
	mu    sync.Mutex
	limit int64
	used  int64
}

func NewSourceBudget(limit int64) *SourceBudget {
	return &SourceBudget{limit: limit}
}

// Retain charges a newly allocated source string once, before publishing it.
func (b *SourceBudget) Retain(path string, size int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if size < 0 || size > b.limit-b.used {
		return fmt.Errorf("%w at %s: %d bytes retained, %d requested, %d limit", ErrSourceBudget, path, b.used, size, b.limit)
	}
	b.used += size
	return nil
}

// RetainedBytes reports the charge across all roots in this invocation.
func (b *SourceBudget) RetainedBytes() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.used
}
