package kafka

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/segmentio/kafka-go"
	"github.com/segmentio/kafka-go/sasl/plain"
)

type ConnectionInput struct {
	Brokers        []string `json:"brokers"`
	Username       string   `json:"username,omitempty"`
	Password       string   `json:"password,omitempty"`
	TLSServerName  string   `json:"tls_server_name,omitempty"`
	TLSCA          string   `json:"tls_ca,omitempty"`
	TLSCert        string   `json:"tls_cert,omitempty"`
	TLSKey         string   `json:"tls_key,omitempty"`
	TLSInsecure    bool     `json:"tls_insecure,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
}
type HealthOutput struct {
	Controller      string `json:"controller"`
	BrokerCount     int    `json:"broker_count"`
	TopicCount      int    `json:"topic_count"`
	PartitionCount  int    `json:"partition_count"`
	UnderReplicated int    `json:"under_replicated_partitions"`
	OfflineReplicas int    `json:"offline_replicas"`
	LatencyMS       int64  `json:"latency_ms"`
}
type BrokerInfo struct {
	ID   int    `json:"id"`
	Host string `json:"host"`
	Port int    `json:"port"`
	Rack string `json:"rack,omitempty"`
}
type BrokersOutput struct {
	Brokers []BrokerInfo `json:"brokers"`
}
type TopicInfo struct {
	Name              string `json:"name"`
	Partitions        int    `json:"partitions"`
	ReplicationFactor int    `json:"replication_factor"`
	UnderReplicated   int    `json:"under_replicated_partitions"`
	OfflineReplicas   int    `json:"offline_replicas"`
}
type TopicsOutput struct {
	Topics []TopicInfo `json:"topics"`
}
type ConsumerGroupInfo struct {
	ID       string `json:"id"`
	Protocol string `json:"protocol"`
	Members  int    `json:"members"`
}
type ConsumerGroupsOutput struct {
	Groups []ConsumerGroupInfo `json:"groups"`
}
type ConsumerLagInput struct {
	Limit int `json:"limit,omitempty"`
}
type ConsumerLagInfo struct {
	Group         string `json:"group"`
	Topic         string `json:"topic"`
	Partition     int    `json:"partition"`
	CurrentOffset int64  `json:"current_offset"`
	EndOffset     int64  `json:"end_offset"`
	Lag           int64  `json:"lag"`
}
type ConsumerLagOutput struct {
	Entries  []ConsumerLagInfo `json:"entries"`
	TotalLag int64             `json:"total_lag"`
}
type TopicPartitionsInput struct {
	Topic string `json:"topic"`
}
type TopicPartitionsOutput struct {
	Topic      string           `json:"topic"`
	Partitions []map[string]any `json:"partitions"`
}
type ClusterInfoOutput struct {
	Controller BrokerInfo   `json:"controller"`
	Brokers    []BrokerInfo `json:"brokers"`
}
type ToolInfo struct{ Name, Description string }

var tools = []ToolInfo{{"kafka_health", "检查 Kafka 集群健康状态并返回监控导出器风格的汇总。"}, {"kafka_brokers", "列出 Kafka Broker。"}, {"kafka_topics", "列出有界的 Kafka 主题指标。"}, {"kafka_consumer_groups", "列出 Kafka 消费者组。"}, {"kafka_consumer_lag", "读取有界的 Kafka 消费者积压量。"}, {"kafka_cluster_info", "读取 Kafka 控制器和 Broker 元数据。"}, {"kafka_topic_partitions", "读取指定 Kafka 主题的分区。"}}

func ListTools() []ToolInfo { return append([]ToolInfo(nil), tools...) }
func InputSchema(extra map[string]any) map[string]any {
	p := map[string]any{"brokers": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1}, "username": map[string]any{"type": "string"}, "password": map[string]any{"type": "string"}, "tls_server_name": map[string]any{"type": "string"}, "tls_insecure": map[string]any{"type": "boolean"}, "timeout_seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 300}}
	for _, key := range []string{"tls_ca", "tls_cert", "tls_key"} {
		p[key] = map[string]any{"type": "string"}
	}
	for k, v := range extra {
		p[k] = v
	}
	return map[string]any{"type": "object", "properties": p, "additionalProperties": false}
}
func open(ctx context.Context, in ConnectionInput) (*kafka.Conn, *kafka.Dialer, error) {
	if len(in.Brokers) == 0 {
		return nil, nil, errors.New("at least one broker is required")
	}

	timeout := 10 * time.Second
	if in.TimeoutSeconds > 0 {
		timeout = time.Duration(in.TimeoutSeconds) * time.Second
	}
	d := &kafka.Dialer{Timeout: timeout, DualStack: true}
	tlsEnabled := in.TLSInsecure || strings.TrimSpace(in.TLSServerName) != "" || strings.TrimSpace(in.TLSCA) != "" || strings.TrimSpace(in.TLSCert) != "" || strings.TrimSpace(in.TLSKey) != ""
	if tlsEnabled {
		t, err := kafkaTLSConfig(in)
		if err != nil {
			return nil, nil, err
		}
		d.TLS = t
	}
	if in.Username != "" {
		if in.Password == "" {
			return nil, nil, errors.New("password is required with username")
		}
		d.SASLMechanism = plain.Mechanism{Username: in.Username, Password: in.Password}
	}
	c, e := DialBrokers(ctx, d, in.Brokers)
	if e != nil {
		return nil, nil, e
	}
	return c, d, nil
}

func kafkaTLSConfig(in ConnectionInput) (*tls.Config, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: strings.TrimSpace(in.TLSServerName), InsecureSkipVerify: in.TLSInsecure}
	if strings.TrimSpace(in.TLSCA) != "" {
		ca, err := kafkaTLSMaterial([]byte(in.TLSCA))
		if err != nil {
			return nil, fmt.Errorf("decode Kafka CA certificate: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			return nil, errors.New("Kafka CA certificate is not valid PEM")
		}
		config.RootCAs = pool
	}
	certText, keyText := strings.TrimSpace(in.TLSCert), strings.TrimSpace(in.TLSKey)
	if certText == "" && keyText == "" {
		return config, nil
	}
	if certText == "" || keyText == "" {
		return nil, errors.New("Kafka client certificate and key must be provided together")
	}
	cert, err := kafkaTLSMaterial([]byte(certText))
	if err != nil {
		return nil, fmt.Errorf("decode Kafka client certificate: %w", err)
	}
	key, err := kafkaTLSMaterial([]byte(keyText))
	if err != nil {
		return nil, fmt.Errorf("decode Kafka client key: %w", err)
	}
	clientCert, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return nil, fmt.Errorf("parse Kafka client certificate: %w", err)
	}
	config.Certificates = []tls.Certificate{clientCert}
	return config, nil
}

func kafkaTLSMaterial(raw []byte) ([]byte, error) {
	value := bytes.TrimSpace(raw)
	if bytes.Contains(value, []byte("-----BEGIN")) {
		return value, nil
	}
	return base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(value)), ""))
}
func Health(ctx context.Context, in ConnectionInput) (HealthOutput, error) {
	started := time.Now()
	c, _, e := open(ctx, in)
	if e != nil {
		return HealthOutput{}, e
	}
	defer c.Close()
	controller, e := c.Controller()
	if e != nil {
		return HealthOutput{}, e
	}
	ps, e := c.ReadPartitions()
	if e != nil {
		return HealthOutput{}, e
	}
	bs, e := c.Brokers()
	if e != nil {
		return HealthOutput{}, e
	}
	topics := map[string]bool{}
	ur, off := 0, 0
	for _, p := range ps {
		topics[p.Topic] = true
		if len(p.Isr) < len(p.Replicas) {
			ur++
		}
		off += len(p.OfflineReplicas)
	}
	return HealthOutput{Controller: fmt.Sprintf("%s:%d", controller.Host, controller.Port), BrokerCount: len(bs), TopicCount: len(topics), PartitionCount: len(ps), UnderReplicated: ur, OfflineReplicas: off, LatencyMS: time.Since(started).Milliseconds()}, nil
}
func Brokers(ctx context.Context, in ConnectionInput) (BrokersOutput, error) {
	c, _, e := open(ctx, in)
	if e != nil {
		return BrokersOutput{}, e
	}
	defer c.Close()
	bs, e := c.Brokers()
	if e != nil {
		return BrokersOutput{}, e
	}
	o := BrokersOutput{Brokers: []BrokerInfo{}}
	for _, b := range bs {
		o.Brokers = append(o.Brokers, BrokerInfo{ID: b.ID, Host: b.Host, Port: b.Port})
	}
	return o, nil
}
func Topics(ctx context.Context, in ConnectionInput) (TopicsOutput, error) {
	c, _, e := open(ctx, in)
	if e != nil {
		return TopicsOutput{}, e
	}
	defer c.Close()
	ps, e := c.ReadPartitions()
	if e != nil {
		return TopicsOutput{}, e
	}
	m := map[string]*TopicInfo{}
	for _, p := range ps {
		x := m[p.Topic]
		if x == nil {
			x = &TopicInfo{Name: p.Topic}
			m[p.Topic] = x
		}
		x.Partitions++
		if len(p.Replicas) > x.ReplicationFactor {
			x.ReplicationFactor = len(p.Replicas)
		}
		if len(p.Isr) < len(p.Replicas) {
			x.UnderReplicated++
		}
		x.OfflineReplicas += len(p.OfflineReplicas)
	}
	o := TopicsOutput{Topics: []TopicInfo{}}
	for _, x := range m {
		o.Topics = append(o.Topics, *x)
	}
	sort.Slice(o.Topics, func(i, j int) bool { return o.Topics[i].Name < o.Topics[j].Name })
	if len(o.Topics) > 1000 {
		o.Topics = o.Topics[:1000]
	}
	return o, nil
}
func ConsumerGroups(ctx context.Context, in ConnectionInput) (ConsumerGroupsOutput, error) {
	c, d, e := open(ctx, in)
	if e != nil {
		return ConsumerGroupsOutput{}, e
	}
	defer c.Close()
	cl := &kafka.Client{Addr: kafka.TCP(in.Brokers...), Timeout: d.Timeout, Transport: &kafka.Transport{TLS: d.TLS, SASL: d.SASLMechanism}}
	r, e := cl.ListGroups(ctx, &kafka.ListGroupsRequest{})
	if e != nil {
		return ConsumerGroupsOutput{}, e
	}
	o := ConsumerGroupsOutput{Groups: []ConsumerGroupInfo{}}
	ids := make([]string, 0, len(r.Groups))
	for _, g := range r.Groups {
		o.Groups = append(o.Groups, ConsumerGroupInfo{ID: g.GroupID, Protocol: g.ProtocolType})
		ids = append(ids, g.GroupID)
	}
	// ListGroups does not include member details. DescribeGroups is best-effort
	// because ACLs may allow discovery while denying group descriptions.
	if len(ids) > 0 {
		if details, e := cl.DescribeGroups(ctx, &kafka.DescribeGroupsRequest{GroupIDs: ids}); e == nil {
			members := make(map[string]int, len(details.Groups))
			for _, group := range details.Groups {
				if group.Error == nil {
					members[group.GroupID] = len(group.Members)
				}
			}
			for i := range o.Groups {
				o.Groups[i].Members = members[o.Groups[i].ID]
			}
		}
	}
	sort.Slice(o.Groups, func(i, j int) bool { return o.Groups[i].ID < o.Groups[j].ID })
	if len(o.Groups) > 1000 {
		o.Groups = o.Groups[:1000]
	}
	return o, nil
}
func ClusterInfo(ctx context.Context, in ConnectionInput) (ClusterInfoOutput, error) {
	c, _, e := open(ctx, in)
	if e != nil {
		return ClusterInfoOutput{}, e
	}
	defer c.Close()
	ctrl, e := c.Controller()
	if e != nil {
		return ClusterInfoOutput{}, e
	}
	bs, e := c.Brokers()
	if e != nil {
		return ClusterInfoOutput{}, e
	}
	o := ClusterInfoOutput{Controller: BrokerInfo{ID: ctrl.ID, Host: ctrl.Host, Port: ctrl.Port}}
	for _, b := range bs {
		o.Brokers = append(o.Brokers, BrokerInfo{ID: b.ID, Host: b.Host, Port: b.Port})
	}
	return o, nil
}
func TopicPartitions(ctx context.Context, in ConnectionInput, arg TopicPartitionsInput) (TopicPartitionsOutput, error) {
	if strings.TrimSpace(arg.Topic) == "" {
		return TopicPartitionsOutput{}, errors.New("topic is required")
	}
	c, _, e := open(ctx, in)
	if e != nil {
		return TopicPartitionsOutput{}, e
	}
	defer c.Close()
	ps, e := c.ReadPartitions(arg.Topic)
	if e != nil {
		return TopicPartitionsOutput{}, e
	}
	o := TopicPartitionsOutput{Topic: arg.Topic, Partitions: []map[string]any{}}
	for _, p := range ps {
		o.Partitions = append(o.Partitions, map[string]any{"partition": p.ID, "leader": fmt.Sprintf("%s:%d", p.Leader.Host, p.Leader.Port), "replicas": len(p.Replicas), "isr": len(p.Isr), "offline_replicas": len(p.OfflineReplicas)})
	}
	return o, nil
}
func ConsumerLag(ctx context.Context, in ConnectionInput, arg ConsumerLagInput) (ConsumerLagOutput, error) {
	limit := arg.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	c, d, err := open(ctx, in)
	if err != nil {
		return ConsumerLagOutput{}, err
	}
	defer c.Close()
	partitions, err := c.ReadPartitions()
	if err != nil {
		return ConsumerLagOutput{}, err
	}
	leaders := make(map[string]kafka.Partition, len(partitions))
	for _, p := range partitions {
		leaders[p.Topic+":"+fmt.Sprint(p.ID)] = p
	}
	client := &kafka.Client{Addr: kafka.TCP(in.Brokers...), Timeout: d.Timeout, Transport: &kafka.Transport{TLS: d.TLS, SASL: d.SASLMechanism}}
	groups, err := client.ListGroups(ctx, &kafka.ListGroupsRequest{})
	if err != nil {
		return ConsumerLagOutput{}, err
	}
	out := ConsumerLagOutput{Entries: []ConsumerLagInfo{}}
	for _, group := range groups.Groups {
		if len(out.Entries) >= limit {
			break
		}
		offsets, e := client.OffsetFetch(ctx, &kafka.OffsetFetchRequest{GroupID: group.GroupID})
		if e != nil || offsets.Error != nil {
			continue
		}
		for topic, values := range offsets.Topics {
			for _, offset := range values {
				if len(out.Entries) >= limit || offset.Error != nil || offset.CommittedOffset < 0 {
					continue
				}
				p, ok := leaders[topic+":"+fmt.Sprint(offset.Partition)]
				if !ok {
					continue
				}
				leader := fmt.Sprintf("%s:%d", p.Leader.Host, p.Leader.Port)
				conn, e := d.DialLeader(ctx, "tcp", leader, topic, offset.Partition)
				if e != nil {
					continue
				}
				end, e := conn.ReadLastOffset()
				_ = conn.Close()
				if e != nil {
					continue
				}
				lag := end - offset.CommittedOffset
				if lag < 0 {
					lag = 0
				}
				out.Entries = append(out.Entries, ConsumerLagInfo{Group: group.GroupID, Topic: topic, Partition: offset.Partition, CurrentOffset: offset.CommittedOffset, EndOffset: end, Lag: lag})
				out.TotalLag += lag
			}
		}
	}
	sort.Slice(out.Entries, func(i, j int) bool {
		if out.Entries[i].Group != out.Entries[j].Group {
			return out.Entries[i].Group < out.Entries[j].Group
		}
		if out.Entries[i].Topic != out.Entries[j].Topic {
			return out.Entries[i].Topic < out.Entries[j].Topic
		}
		return out.Entries[i].Partition < out.Entries[j].Partition
	})
	return out, nil
}

func DialBrokers(ctx context.Context, d *kafka.Dialer, brokers []string) (*kafka.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, d.Timeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	last := errors.New("no Kafka broker available")
	for i, broker := range brokers {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		attempt, stop := context.WithTimeout(ctx, time.Until(deadline)/time.Duration(len(brokers)-i))
		conn, err := d.DialContext(attempt, "tcp", strings.TrimSpace(broker))
		stop()
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}
