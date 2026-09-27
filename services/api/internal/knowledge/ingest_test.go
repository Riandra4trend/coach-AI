package knowledge

import (
	"testing"
	"time"

	"github.com/riverqueue/river"
)

// The override must be the method River calls: a mismatched signature would compile but leave
// long manuals on River's one-minute default.
func TestIngestWorkerTimeoutOverridesRiverDefault(t *testing.T) {
	var worker river.Worker[IngestArgs] = &ingestWorker{}
	if got := worker.Timeout(&river.Job[IngestArgs]{}); got != 20*time.Minute {
		t.Fatalf("ingestion timeout is %v, want 20m", got)
	}
}
