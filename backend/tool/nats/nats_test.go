package nats

import (
	"context"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	gnats "github.com/nats-io/nats.go"
)

func TestJetStreamToolsReadServerState(t *testing.T) {
	server, err := natsserver.NewServer(&natsserver.Options{JetStream: true, StoreDir: t.TempDir(), Port: -1})
	if err != nil {
		t.Fatal(err)
	}
	go server.Start()
	if !server.ReadyForConnections(5 * time.Second) {
		t.Fatal("NATS test server did not start")
	}
	defer server.Shutdown()

	connection := ConnectionInput{URL: server.ClientURL()}
	nc, err := gnats.Connect(server.ClientURL())
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, err := nc.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = js.AddStream(&gnats.StreamConfig{Name: "EVENTS", Subjects: []string{"events.>"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = js.AddConsumer("EVENTS", &gnats.ConsumerConfig{Durable: "WORKER"}); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	health, err := Health(ctx, connection)
	if err != nil || health["status"] != "ok" {
		t.Fatalf("Health() = %#v, %v", health, err)
	}
	if jetstream := health["jetstream"].(map[string]any); jetstream["available"] != true {
		t.Fatalf("Health() JetStream = %#v, want available", jetstream)
	}
	streams, err := Streams(ctx, connection, 10)
	if err != nil || len(streams) != 1 || streams[0] != "EVENTS" {
		t.Fatalf("Streams() = %#v, %v", streams, err)
	}
	consumers, err := Consumers(ctx, connection, "EVENTS", 10)
	if err != nil || len(consumers) != 1 || consumers[0] != "WORKER" {
		t.Fatalf("Consumers() = %#v, %v", consumers, err)
	}
	if _, err = ConsumerInfo(ctx, connection, "EVENTS", "WORKER"); err != nil {
		t.Fatalf("ConsumerInfo() = %v", err)
	}
}

func TestHealthAcceptsCoreNATSWithoutJetStream(t *testing.T) {
	server, err := natsserver.NewServer(&natsserver.Options{Port: -1})
	if err != nil {
		t.Fatal(err)
	}
	go server.Start()
	if !server.ReadyForConnections(5 * time.Second) {
		t.Fatal("NATS test server did not start")
	}
	defer server.Shutdown()

	health, err := Health(context.Background(), ConnectionInput{URL: server.ClientURL()})
	if err != nil || health["status"] != "ok" {
		t.Fatalf("Health() = %#v, %v", health, err)
	}
	jetstream, ok := health["jetstream"].(map[string]any)
	if !ok || jetstream["available"] != false || jetstream["reason"] == "" {
		t.Fatalf("Health() JetStream = %#v, want unavailable reason", health["jetstream"])
	}
}

func TestTLSConfigurationRequiresClientCertificateAndKeyTogether(t *testing.T) {
	if _, err := natsTLSConfig(ConnectionInput{TLSCert: "Y2VydA=="}); err == nil {
		t.Fatal("natsTLSConfig accepted a client certificate without a key")
	}
	if _, err := natsTLSConfig(ConnectionInput{TLSKey: "a2V5"}); err == nil {
		t.Fatal("natsTLSConfig accepted a client key without a certificate")
	}
	if _, err := natsTLSConfig(ConnectionInput{TLSCA: "not-base64"}); err == nil {
		t.Fatal("natsTLSConfig accepted invalid CA material")
	}
}
