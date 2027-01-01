package config

import (
	"net/netip"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestServiceRoles(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want []string
	}{
		{"", []string{"server", "scheduler", "worker"}},
		{"  ", []string{"server", "scheduler", "worker"}},
		{"server", []string{"server"}},
		{"worker, scheduler,worker", []string{"worker", "scheduler"}},
		{"server,scheduler, worker", []string{"server", "scheduler", "worker"}},
	} {
		t.Setenv("OPSK_SERVICE_ROLES", tc.raw)
		cfg, err := Load()
		if err != nil || !reflect.DeepEqual(cfg.ServiceRoles, tc.want) {
			t.Fatalf("%q: %v %v", tc.raw, cfg.ServiceRoles, err)
		}
		for _, role := range tc.want {
			if !cfg.HasRole(role) {
				t.Fatalf("missing %s", role)
			}
		}
		if cfg.HasRole("api") {
			t.Fatal("obsolete role accepted")
		}
	}
	for _, raw := range []string{"api", "server,", "SERVER", ",", "worker,,scheduler", "server,unknown"} {
		t.Setenv("OPSK_SERVICE_ROLES", raw)
		if _, err := Load(); err == nil {
			t.Fatalf("accepted invalid roles %q", raw)
		}
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Setenv("OPSK_BASE_PATH", "/test-ops")
	t.Setenv("OPSK_ENVIRONMENT", "test")
	t.Setenv("OPSK_LISTEN_PORT", "9090")
	t.Setenv("OPSK_DB_HOST", "test:5432")
	t.Setenv("OPSK_DB_NAME", "test")
	t.Setenv("OPSK_DB_USER", "test")
	t.Setenv("OPSK_DB_PASSWORD", "test password")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Environment != "test" || cfg.ListenPort != 9090 {
		t.Fatalf("Load() returned unexpected config: %#v", cfg)
	}
	if cfg.LogFormat != "raw" {
		t.Fatalf("Load() LogFormat = %q, want raw", cfg.LogFormat)
	}
	if cfg.StorageBackend != "postgres" {
		t.Fatalf("Load() storage backend = %q, want postgres", cfg.StorageBackend)
	}
	if cfg.CacheBackend != "postgres" {
		t.Fatalf("Load() cache backend = %q, want postgres", cfg.CacheBackend)
	}
	if cfg.StorageS3Provider != "minio" {
		t.Fatalf("Load() S3 provider = %q, want minio", cfg.StorageS3Provider)
	}
	if cfg.MQBackend != "postgres" || cfg.MQPollInterval != time.Second || cfg.NATSPrefix != "opsseek" {
		t.Fatalf("Load() notification queue config = %q, %s", cfg.MQBackend, cfg.MQPollInterval)
	}
	if !cfg.LogHealthIgnore {
		t.Fatalf("Load() LogHealthIgnore = false, want true")
	}
	if cfg.ShutdownTimeout != 10*time.Second || cfg.DependencyTimeout != 2*time.Second || cfg.ReadTimeout != 15*time.Minute {
		t.Fatalf("Load() returned unexpected timeouts: %#v", cfg)
	}
	if cfg.BasePath != "/test-ops" {
		t.Fatalf("Load() returned unexpected base path: %#v", cfg)
	}
	if cfg.CookieSecure || cfg.SessionAccessTTL != 30*time.Minute || cfg.SessionRefreshTTL != 30*24*time.Hour {
		t.Fatalf("Load() returned unexpected session config: %#v", cfg)
	}
	if len(cfg.TrustedProxies) != 0 {
		t.Fatalf("Load() TrustedProxies = %#v, want empty", cfg.TrustedProxies)
	}
	if cfg.ConnectorTimeout != 10*time.Second || cfg.ConnectorMaxConcurrency != 8 || cfg.ConnectorMaxResponseBytes != 4<<20 {
		t.Fatalf("Load() returned unexpected connector config: %#v", cfg)
	}
	if cfg.DiagnosisCollaboration != 2 || cfg.DiagnosisMaxSubagents != 8 || cfg.DiagnosisSubagentConcurrency != 4 {
		t.Fatalf("Load() diagnosis collaboration defaults = %d/%d/%d", cfg.DiagnosisCollaboration, cfg.DiagnosisMaxSubagents, cfg.DiagnosisSubagentConcurrency)
	}
	if cfg.EngineMaxConcurrency != 16 {
		t.Fatalf("Load() EngineMaxConcurrency = %d, want 16", cfg.EngineMaxConcurrency)
	}
	if cfg.HTTPMaxBodyBytes != 5<<20 || cfg.RepositoryCacheRoot != "/tmp/opsseek-repository-cache" || cfg.RepositoryCacheMaxBytes != 4<<30 || cfg.RepositoryTimeout != 5*time.Minute || cfg.HTTPRateLimitPerMinute != 600 || len(cfg.AllowedOrigins) != 0 {
		t.Fatalf("Load() returned unexpected HTTP security config: %#v", cfg)
	}
}

func TestLoadEngineConcurrencyLimit(t *testing.T) {
	t.Setenv("OPSK_ENGINE_MAX_CONCURRENCY", "64")
	cfg, err := Load()
	if err != nil || cfg.EngineMaxConcurrency != 64 {
		t.Fatalf("Load() EngineMaxConcurrency = %d, err=%v", cfg.EngineMaxConcurrency, err)
	}
	for _, value := range []string{"0", "129", "invalid"} {
		t.Setenv("OPSK_ENGINE_MAX_CONCURRENCY", value)
		cfg, err = Load()
		if err != nil || cfg.EngineMaxConcurrency != 16 {
			t.Fatalf("invalid engine concurrency %q = %d, err=%v", value, cfg.EngineMaxConcurrency, err)
		}
	}
}

func TestLoadUsesSafeDiagnosisCollaborationLimits(t *testing.T) {
	t.Setenv("OPSK_DIAGNOSIS_COLLABORATION", "5")
	t.Setenv("OPSK_DIAGNOSIS_MAX_SUBAGENTS", "9")
	t.Setenv("OPSK_DIAGNOSIS_SUBAGENT_CONCURRENCY", "3")
	cfg, err := Load()
	if err != nil || cfg.DiagnosisCollaboration != 5 || cfg.DiagnosisMaxSubagents != 9 || cfg.DiagnosisSubagentConcurrency != 3 {
		t.Fatalf("Load() diagnosis limits = %d/%d/%d, err=%v", cfg.DiagnosisCollaboration, cfg.DiagnosisMaxSubagents, cfg.DiagnosisSubagentConcurrency, err)
	}
	for _, key := range []string{"OPSK_DIAGNOSIS_COLLABORATION", "OPSK_DIAGNOSIS_MAX_SUBAGENTS", "OPSK_DIAGNOSIS_SUBAGENT_CONCURRENCY"} {
		t.Setenv(key, "999")
	}
	cfg, err = Load()
	if err != nil || cfg.DiagnosisCollaboration != 2 || cfg.DiagnosisMaxSubagents != 8 || cfg.DiagnosisSubagentConcurrency != 4 {
		t.Fatalf("invalid diagnosis limits did not use safe defaults: %d/%d/%d err=%v", cfg.DiagnosisCollaboration, cfg.DiagnosisMaxSubagents, cfg.DiagnosisSubagentConcurrency, err)
	}
}

func TestLoadAcceptsHTTPSOriginsAndHTTPLimits(t *testing.T) {
	t.Setenv("OPSK_ALLOWED_ORIGINS", "https://ops.example.com, http://localhost:5173, https://OPS.EXAMPLE.COM")
	t.Setenv("OPSK_HTTP_MAX_BODY_SIZE", "4KiB")
	t.Setenv("OPSK_HTTP_READ_TIMEOUT", "2m")
	t.Setenv("OPSK_HTTP_RATE_LIMIT_PER_MINUTE", "120")
	t.Setenv("OPSK_OTEL_ENDPOINT", "https://otel.example.com")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(cfg.AllowedOrigins) != 2 || cfg.HTTPMaxBodyBytes != 4096 || cfg.ReadTimeout != 2*time.Minute || cfg.HTTPRateLimitPerMinute != 120 {
		t.Fatalf("Load() HTTP config = %#v", cfg)
	}
	if cfg.OTLPExporterEndpoint != "https://otel.example.com" {
		t.Fatalf("Load() telemetry endpoint = %q", cfg.OTLPExporterEndpoint)
	}
}

func TestLoadRejectsInvalidOriginsAndHTTPLimits(t *testing.T) {
	for _, test := range []struct{ key, value string }{
		{key: "OPSK_ALLOWED_ORIGINS", value: "https://example.com/path"},
		{key: "OPSK_ALLOWED_ORIGINS", value: "javascript:alert(1)"},
		{key: "OPSK_HTTP_MAX_BODY_SIZE", value: "100B"},
		{key: "OPSK_HTTP_READ_TIMEOUT", value: "0s"},
		{key: "OPSK_HTTP_RATE_LIMIT_PER_MINUTE", value: "0"},
	} {
		t.Run(test.key+test.value, func(t *testing.T) {
			t.Setenv(test.key, test.value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load() error = nil for %s=%q", test.key, test.value)
			}
		})
	}
}

func TestLoadParsesRepositoryBundleSize(t *testing.T) {
	for _, test := range []struct {
		value string
		want  int64
	}{
		{"10MiB", 10 << 20},
		{"100MB", 100 * 1000 * 1000},
		{"1GiB", 1 << 30},
		{"1GB", 1000 * 1000 * 1000},
		{"10485760", 10 << 20},
	} {
		t.Run(test.value, func(t *testing.T) {
			t.Setenv("OPSK_REPOSITORY_MAX_BUNDLE_SIZE", test.value)
			cfg, err := Load()
			if err != nil || cfg.RepositoryMaxBundleBytes != test.want {
				t.Fatalf("Load() bundle size = %d, want %d, err=%v", cfg.RepositoryMaxBundleBytes, test.want, err)
			}
		})
	}
	for _, value := range []string{"", "12XB", "0B", "512KiB", "5GiB", "1.5GiB"} {
		t.Run("invalid_"+value, func(t *testing.T) {
			t.Setenv("OPSK_REPOSITORY_MAX_BUNDLE_SIZE", value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load() accepted invalid bundle size %q", value)
			}
		})
	}
}

func TestLoadParsesRepositoryTimeout(t *testing.T) {
	t.Setenv("OPSK_REPOSITORY_TIMEOUT", "2m")
	cfg, err := Load()
	if err != nil || cfg.RepositoryTimeout != 2*time.Minute {
		t.Fatalf("Load() RepositoryTimeout = %s, err=%v", cfg.RepositoryTimeout, err)
	}
}

func TestLoadParsesAllSizeEnvironments(t *testing.T) {
	t.Setenv("OPSK_HTTP_MAX_BODY_SIZE", "5MiB")
	t.Setenv("OPSK_CONNECTOR_MAX_RESPONSE_SIZE", "4MB")
	t.Setenv("OPSK_REPOSITORY_MAX_BUNDLE_SIZE", "1GiB")
	t.Setenv("OPSK_REPOSITORY_CACHE_MAX_SIZE", "4GiB")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPMaxBodyBytes != 5<<20 || cfg.ConnectorMaxResponseBytes != 4*1000*1000 || cfg.RepositoryMaxBundleBytes != 1<<30 || cfg.RepositoryCacheMaxBytes != 4<<30 {
		t.Fatalf("Load() size config = %#v", cfg)
	}
}

func TestLoadRejectsInvalidStorageBackends(t *testing.T) {
	tests := []struct {
		key   string
		value string
	}{
		{key: "OPSK_STORAGE_BACKEND", value: "redis"},
		{key: "OPSK_MQ_BACKEND", value: "redis"},
		{key: "OPSK_CACHE_BACKEND", value: "filesystem"},
	}
	for _, test := range tests {
		t.Run(test.key, func(t *testing.T) {
			t.Setenv(test.key, test.value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load() error = nil for %s=%q", test.key, test.value)
			}
		})
	}
}

func TestLoadRequiresRedisURLOnlyForRedisCache(t *testing.T) {
	t.Setenv("OPSK_CACHE_BACKEND", "redis")
	t.Setenv("OPSK_REDIS_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil, want Redis URL validation")
	}
	t.Setenv("OPSK_REDIS_URL", "redis://cache:6379/2")
	cfg, err := Load()
	if err != nil || cfg.CacheBackend != "redis" || cfg.RedisURL != "redis://cache:6379/2" {
		t.Fatalf("Load() Redis config = %#v, err=%v", cfg, err)
	}
}

func TestLoadRequiresNATSURLForNATSQueue(t *testing.T) {
	t.Setenv("OPSK_MQ_BACKEND", "nats")
	t.Setenv("OPSK_NATS_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil, want NATS URL validation")
	}
	t.Setenv("OPSK_NATS_URL", "nats://localhost:4222")
	cfg, err := Load()
	if err != nil || cfg.MQBackend != "nats" || cfg.NATSURL != "nats://localhost:4222" || cfg.NATSPrefix != "opsseek" {
		t.Fatalf("Load() NATS config = %#v, err=%v", cfg, err)
	}
	t.Setenv("OPSK_NATS_PREFIX", "team-a")
	cfg, err = Load()
	if err != nil || cfg.NATSPrefix != "team-a" {
		t.Fatalf("Load() NATS prefix = %#v, err=%v", cfg, err)
	}
	t.Setenv("OPSK_NATS_PREFIX", "team_a")
	if _, err := Load(); err == nil {
		t.Fatal("Load() accepted invalid NATS prefix")
	}
}

func TestLoadUsesGenericStorageEnvironment(t *testing.T) {
	t.Setenv("OPSK_STORAGE_BACKEND", "s3")
	t.Setenv("OPSK_REPOSITORY_LOCAL_ROOT", "/srv/opsseek/repositories")
	t.Setenv("OPSK_STORAGE_S3_PROVIDER", "minio")
	t.Setenv("OPSK_STORAGE_S3_ENDPOINT", "https://storage.example.test")
	t.Setenv("OPSK_STORAGE_S3_BUCKET", "opsseek")
	t.Setenv("OPSK_STORAGE_S3_PREFIX", "bundles")
	t.Setenv("OPSK_STORAGE_S3_ACCESS_KEY", "access")
	t.Setenv("OPSK_STORAGE_S3_SECRET_KEY", "secret")
	t.Setenv("OPSK_STORAGE_S3_USE_SSL", "true")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.StorageBackend != "s3" || cfg.RepositoryLocalRoot != "/srv/opsseek/repositories" || cfg.StorageS3Provider != "minio" || cfg.StorageS3Endpoint != "https://storage.example.test" || cfg.StorageS3Bucket != "opsseek" || cfg.StorageS3Prefix != "bundles" || cfg.StorageS3AccessKey != "access" || cfg.StorageS3SecretKey != "secret" || !cfg.StorageS3UseSSL {
		t.Fatalf("Load() storage config = %#v", cfg)
	}
}

func TestLoadAcceptsConnectorLimits(t *testing.T) {
	t.Setenv("OPSK_CONNECTOR_TIMEOUT", "3s")
	t.Setenv("OPSK_CONNECTOR_MAX_CONCURRENCY", "12")
	t.Setenv("OPSK_CONNECTOR_MAX_RESPONSE_SIZE", "2MiB")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.ConnectorTimeout != 3*time.Second || cfg.ConnectorMaxConcurrency != 12 || cfg.ConnectorMaxResponseBytes != 2097152 {
		t.Fatalf("Load() connector config = %#v", cfg)
	}
}

func TestLoadRejectsInvalidConnectorLimits(t *testing.T) {
	tests := []struct {
		key   string
		value string
	}{
		{key: "OPSK_CONNECTOR_TIMEOUT", value: "0s"},
		{key: "OPSK_CONNECTOR_MAX_CONCURRENCY", value: "0"},
		{key: "OPSK_CONNECTOR_MAX_RESPONSE_SIZE", value: "128B"},
	}
	for _, test := range tests {
		t.Run(test.key, func(t *testing.T) {
			t.Setenv(test.key, test.value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load() error = nil for %s=%q", test.key, test.value)
			}
		})
	}
}

func TestLoadAcceptsTrustedProxies(t *testing.T) {
	t.Setenv("OPSK_TRUSTED_PROXIES", "10.0.0.0/8, 192.0.2.10, 2001:db8::/32, 192.0.2.10/32")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("192.0.2.10/32"),
		netip.MustParsePrefix("2001:db8::/32"),
	}
	if len(cfg.TrustedProxies) != len(want) {
		t.Fatalf("Load() TrustedProxies = %#v, want %#v", cfg.TrustedProxies, want)
	}
	for index := range want {
		if cfg.TrustedProxies[index] != want[index] {
			t.Fatalf("Load() TrustedProxies[%d] = %v, want %v", index, cfg.TrustedProxies[index], want[index])
		}
	}
}

func TestLoadRejectsInvalidTrustedProxy(t *testing.T) {
	for _, value := range []string{"10.0.0.0/99", "proxy.example.com", "10.0.0.1,,10.0.0.2"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("OPSK_TRUSTED_PROXIES", value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load() error = nil for OPSK_TRUSTED_PROXIES=%q", value)
			}
		})
	}
}

func TestLoadAcceptsLogFormats(t *testing.T) {
	for _, format := range []string{"raw", "text", "json"} {
		t.Run(format, func(t *testing.T) {
			t.Setenv("OPSK_LOG_FORMAT", format)
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.LogFormat != format {
				t.Fatalf("Load() LogFormat = %q, want %q", cfg.LogFormat, format)
			}
		})
	}
}

func TestLoadRejectsInvalidLogFormat(t *testing.T) {
	t.Setenv("OPSK_LOG_FORMAT", "pretty")

	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil, want invalid log format error")
	}
}

func TestLoadHealthRequestLogging(t *testing.T) {
	t.Setenv("OPSK_LOG_HEALTH_IGNORE", "false")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.LogHealthIgnore {
		t.Fatal("Load() LogHealthIgnore = true, want false")
	}

	t.Setenv("OPSK_LOG_HEALTH_IGNORE", "sometimes")
	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil for invalid OPSK_LOG_HEALTH_IGNORE")
	}
}

func TestLoadRejectsInvalidDuration(t *testing.T) {
	t.Setenv("OPSK_SHUTDOWN_TIMEOUT", "later")

	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil, want invalid duration error")
	}
}

func TestLoadRequiresSecureCookiesInProduction(t *testing.T) {
	t.Setenv("OPSK_ENVIRONMENT", "production")
	t.Setenv("OPSK_DB_HOST", "production-db:5432")
	t.Setenv("OPSK_DB_PASSWORD", "production password")
	t.Setenv("OPSK_COOKIE_SECURE", "false")
	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil for insecure production cookies")
	}

	t.Setenv("OPSK_COOKIE_SECURE", "true")
	cfg, err := Load()
	if err != nil || !cfg.CookieSecure {
		t.Fatalf("Load() = %#v, %v", cfg, err)
	}
}

func TestLoadRejectsDevelopmentDefaultsInProduction(t *testing.T) {
	t.Setenv("OPSK_ENVIRONMENT", "production")
	t.Setenv("OPSK_COOKIE_SECURE", "true")
	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil for production development database defaults")
	}

	t.Setenv("OPSK_DB_HOST", "production-db:5432")
	t.Setenv("OPSK_DB_PASSWORD", "production password")
	t.Setenv("OPSK_ALLOWED_ORIGINS", "http://ops.example.com")
	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil for production HTTP origin")
	}
}

func TestLoadBuildsDatabaseURLFromParts(t *testing.T) {
	t.Setenv("OPSK_DB_HOST", "db.example.test:5432")
	t.Setenv("OPSK_DB_NAME", "ops data")
	t.Setenv("OPSK_DB_USER", "app user")
	t.Setenv("OPSK_DB_PASSWORD", "p@ss word")
	t.Setenv("OPSK_DB_SSLMODE", "verify-full")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.DatabaseURL != "postgres://app%20user:p%40ss%20word@db.example.test:5432/ops%20data?sslmode=verify-full" {
		t.Fatalf("DatabaseURL = %q", cfg.DatabaseURL)
	}
}

func TestLoadRejectsInvalidDatabaseConfiguration(t *testing.T) {
	for _, test := range []struct{ key, value string }{
		{"OPSK_DB_HOST", "bad host"},
		{"OPSK_DB_SSLMODE", "unsafe"},
	} {
		t.Run(test.key, func(t *testing.T) {
			t.Setenv(test.key, test.value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load() error = nil for %s=%q", test.key, test.value)
			}
		})
	}
}

func TestLoadRejectsInvalidSessionConfiguration(t *testing.T) {
	for _, test := range []struct {
		name  string
		key   string
		value string
	}{
		{name: "cookie boolean", key: "OPSK_COOKIE_SECURE", value: "sometimes"},
		{name: "access duration", key: "OPSK_SESSION_ACCESS_TTL", value: "soon"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(test.key, test.value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load() error = nil for %s=%q", test.key, test.value)
			}
		})
	}

	t.Run("refresh must exceed access", func(t *testing.T) {
		t.Setenv("OPSK_SESSION_ACCESS_TTL", "1h")
		t.Setenv("OPSK_SESSION_REFRESH_TTL", "1h")
		if _, err := Load(); err == nil {
			t.Fatal("Load() error = nil for equal session TTLs")
		}
	})
}

func TestLoadRejectsInvalidListenPort(t *testing.T) {
	for _, value := range []string{"0", "65536", "http", "8080x"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("OPSK_LISTEN_PORT", value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load() error = nil for OPSK_LISTEN_PORT=%q", value)
			}
		})
	}
}

func TestLoadAcceptsBasePaths(t *testing.T) {
	for _, basePath := range []string{"/", "/opsseek", "/platform/opsseek"} {
		t.Run(basePath, func(t *testing.T) {
			t.Setenv("OPSK_BASE_PATH", basePath)
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.BasePath != basePath {
				t.Fatalf("Load() BasePath = %q, want %q", cfg.BasePath, basePath)
			}
		})
	}
}

func TestLoadRejectsInvalidBasePath(t *testing.T) {
	invalidBasePaths := []string{"", "opsseek", "OpsSeek", "/ops_seek", "/opsseek/", "//opsseek", "/-opsseek", "/opsseek-"}
	invalidBasePaths = append(invalidBasePaths, "/"+strings.Repeat("a", maxBasePathLength))
	for _, basePath := range invalidBasePaths {
		t.Run(basePath, func(t *testing.T) {
			t.Setenv("OPSK_BASE_PATH", basePath)
			if _, err := Load(); err == nil {
				t.Fatalf("Load() error = nil for OPSK_BASE_PATH=%q", basePath)
			}
		})
	}
}

func TestLoadMCPEnhancedSecurityDefaultsOffAndCanBeEnabled(t *testing.T) {
	t.Cleanup(func() { _ = os.Unsetenv("OPSK_MCP_ENHANCED_SECURITY") })
	_ = os.Unsetenv("OPSK_MCP_ENHANCED_SECURITY")
	cfg, err := Load()
	if err != nil || cfg.MCPEnhancedSecurity {
		t.Fatalf("default MCP security=%v err=%v, want disabled", cfg.MCPEnhancedSecurity, err)
	}
	t.Setenv("OPSK_MCP_ENHANCED_SECURITY", "true")
	cfg, err = Load()
	if err != nil || !cfg.MCPEnhancedSecurity {
		t.Fatalf("enabled MCP security=%v err=%v, want enabled", cfg.MCPEnhancedSecurity, err)
	}
}

func TestMQBackendHasSameDefaultsAndSelectionInEveryEnvironment(t *testing.T) {
	for _, environment := range []string{"production", "test"} {
		for _, backend := range []string{"", "postgres", "memory", "nats"} {
			t.Run(environment+"/"+backend, func(t *testing.T) {
				t.Setenv("OPSK_ENVIRONMENT", environment)
				t.Setenv("OPSK_MQ_BACKEND", backend)
				if backend == "" {
					if err := os.Unsetenv("OPSK_MQ_BACKEND"); err != nil {
						t.Fatal(err)
					}
				}
				t.Setenv("OPSK_NATS_URL", "nats://127.0.0.1:4222")
				t.Setenv("OPSK_DB_HOST", "database:5432")
				t.Setenv("OPSK_DB_USER", "opsseek")
				t.Setenv("OPSK_DB_NAME", "opsseek")
				t.Setenv("OPSK_DB_PASSWORD", "test-config-only")
				cfg, err := Load()
				if err != nil {
					t.Fatal(err)
				}
				expected := backend
				if expected == "" {
					expected = "postgres"
				}
				if cfg.MQBackend != expected {
					t.Fatalf("backend=%q want=%q", cfg.MQBackend, expected)
				}
			})
		}
	}
}

func TestHistoryRetentionConfig(t *testing.T) {
	t.Setenv("OPSK_HISTORY_MODE", "preview")
	cfg, err := Load()
	if err != nil || cfg.HistoryMode != "preview" || cfg.HistoryDebugDays != 7 || cfg.HistoryBatch != 500 {
		t.Fatalf("invalid retention defaults %v", err)
	}
	for key, value := range map[string]string{"OPSK_HISTORY_MODE": "remove", "OPSK_HISTORY_HOUR_UTC": "24", "OPSK_HISTORY_BATCH": "5001", "OPSK_HISTORY_CREDENTIAL_DAYS": "0"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			if _, err := Load(); err == nil {
				t.Fatal("invalid value accepted")
			}
		})
	}
}
