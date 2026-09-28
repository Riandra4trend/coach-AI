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
	if got := worker.Timeout(&river.Job[IngestArgs]{}); got != 45*time.Minute {
		t.Fatalf("ingestion timeout is %v, want 45m", got)
	}
}

// Like the timeout, the queue only applies if River finds the method through its interface.
func TestIngestJobsUseTheSerialKnowledgeQueue(t *testing.T) {
	var academy, library river.JobArgsWithInsertOpts = IngestArgs{OrganizationID: "org"}, IngestArgs{}
	if got := academy.InsertOpts().Queue; got != QueueName || library.InsertOpts().Queue != QueueName {
		t.Fatalf("ingestion jobs go to queue %q, want %q", got, QueueName)
	}
	if academy.InsertOpts().Priority >= library.InsertOpts().Priority {
		t.Fatalf("an academy document must run before the shared library: priorities %d and %d",
			academy.InsertOpts().Priority, library.InsertOpts().Priority)
	}
}
