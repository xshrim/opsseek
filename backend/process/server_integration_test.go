//go:build integration

package process

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"opsseek/backend/config"
	"opsseek/backend/health"

	"github.com/jackc/pgx/v5"
)

func TestRoleCombinationsStartAndStop(t *testing.T) {
	dsn := os.Getenv("OPSK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("OPSK_TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	schema := fmt.Sprintf("process_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	separator := "?"
	if strings.Contains(dsn, "?") {
		separator = "&"
	}
	testDSN := dsn + separator + "search_path=" + schema
	// Scheduler first also verifies that a background-only process can bootstrap an empty schema.
	for _, roles := range []string{"scheduler", "worker", "server", "server,scheduler", "server,worker", "scheduler,worker", ""} {
		t.Run("roles="+roles, func(t *testing.T) {
			t.Setenv("OPSK_SERVICE_ROLES", roles)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			cfg.DatabaseURL, cfg.OTLPExporterEndpoint, cfg.Environment = testDSN, "", "test"
			cfg.StorageBackend = "postgres"
			cfg.InspectionScheduleInterval, cfg.MQPollInterval = 20*time.Millisecond, 20*time.Millisecond
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			cfg.ListenPort = listener.Addr().(*net.TCPAddr).Port
			listener.Close()
			runCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- Run(runCtx, slog.New(slog.NewTextHandler(io.Discard, nil)), cfg) }()
			client := &http.Client{Timeout: time.Second}
			url := fmt.Sprintf("http://127.0.0.1:%d%s", cfg.ListenPort, cfg.BasePath)
			var report health.Report
			deadline := time.Now().Add(20 * time.Second)
			ready := false
			for time.Now().Before(deadline) {
				select {
				case err := <-done:
					t.Fatalf("early process exit: %v", err)
				default:
				}
				response, err := client.Get(url + "/health/ready")
				if err == nil {
					_ = json.NewDecoder(response.Body).Decode(&report)
					response.Body.Close()
					if response.StatusCode == 200 {
						ready = true
						break
					}
				}
				time.Sleep(20 * time.Millisecond)
			}
			if !ready {
				t.Fatalf("never ready: %+v", report)
			}
			details := report.Checks["background"].Details.(map[string]any)
			if queues, ok := details["queues"].([]any); !ok || len(queues) != 3 {
				t.Fatalf("readiness missing queue snapshots: %+v", details)
			}
			modules := details["modules"].(map[string]any)
			for module, expected := range map[string]bool{"scheduler": cfg.HasRole("scheduler"), "execution-01": cfg.HasRole("worker") || cfg.HasRole("server"), "notification": cfg.HasRole("worker"), "notification-dispatch": cfg.HasRole("worker"), "queue-monitor": true} {
				_, ok := modules[module]
				if ok != expected {
					t.Fatalf("module %s: present=%v expected=%v", module, ok, expected)
				}
			}
			response, err := client.Get(url + "/api/v1/auth/bootstrap")
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			if !cfg.HasRole("server") && response.StatusCode != 404 {
				t.Fatalf("background role exposed business API: %d", response.StatusCode)
			}
			if cfg.HasRole("server") && response.StatusCode != http.StatusOK {
				t.Fatalf("server role did not expose business API: %d", response.StatusCode)
			}
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(12 * time.Second):
				t.Fatal("shutdown did not join background loops")
			}
		})
	}
}
