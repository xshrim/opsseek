package connector

import (
	"testing"
)

func TestSnapshotEvaluateUsesFactsAndDoesNotDuplicateConnectorFindings(t *testing.T) {
	items := EvaluateDiagnosticSnapshot(DiagnosticSnapshot{Kind: "Kafka", Facts: map[string]any{"offline_replicas": int64(1)}, Findings: []Finding{{Code: "kafka.offline_replicas", Severity: "critical", Message: "upstream"}}})
	if len(items) != 1 || items[0].Code != "kafka.offline_replicas" {
		t.Fatalf("findings = %#v", items)
	}
}

func TestSnapshotEvaluateUsesDeterministicThresholds(t *testing.T) {
	items := EvaluateDiagnosticSnapshot(DiagnosticSnapshot{Kind: "PostgreSQL", Facts: map[string]any{"long_running_queries": 1}})
	if len(items) != 1 || items[0].Code != "postgresql.long_running_queries" {
		t.Fatalf("findings = %#v", items)
	}
}
