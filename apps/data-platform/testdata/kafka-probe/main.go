package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/segmentio/kafka-go"
)

type record struct {
	Topic     string            `json:"topic"`
	Partition int               `json:"partition"`
	Offset    int64             `json:"offset"`
	Key       string            `json:"key,omitempty"`
	Value     json.RawMessage   `json:"value,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
}

func main() {
	action := flag.String("action", "offsets", "offsets, group-offsets, publish, or tail")
	brokersRaw := flag.String("brokers", "10.1.50.9:9092", "comma-separated Kafka brokers")
	topic := flag.String("topic", "", "Kafka topic")
	file := flag.String("file", "", "message JSON file for publish")
	key := flag.String("key", "", "message key for publish")
	group := flag.String("group", "", "consumer group for group-offsets")
	allowInvalid := flag.Bool("allow-invalid", false, "allow publishing a non-JSON payload")
	limit := flag.Int("limit", 10, "maximum records per partition for tail")
	flag.Parse()

	brokers := compact(strings.Split(*brokersRaw, ","))
	if len(brokers) == 0 || strings.TrimSpace(*topic) == "" {
		fatalf("brokers and topic are required")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	switch strings.ToLower(strings.TrimSpace(*action)) {
	case "offsets":
		if err := printOffsets(ctx, brokers, *topic); err != nil {
			fatalf("offsets: %v", err)
		}
	case "group-offsets":
		if strings.TrimSpace(*group) == "" {
			fatalf("group is required for group-offsets")
		}
		if err := printGroupOffsets(ctx, brokers, *topic, *group); err != nil {
			fatalf("group offsets: %v", err)
		}
	case "publish":
		if strings.TrimSpace(*file) == "" {
			fatalf("file is required for publish")
		}
		if err := publish(ctx, brokers, *topic, *key, *file, *allowInvalid); err != nil {
			fatalf("publish: %v", err)
		}
	case "tail":
		if *limit <= 0 || *limit > 100 {
			fatalf("limit must be between 1 and 100")
		}
		if err := tail(ctx, brokers, *topic, *limit); err != nil {
			fatalf("tail: %v", err)
		}
	default:
		fatalf("unsupported action %q", *action)
	}
}

func printGroupOffsets(ctx context.Context, brokers []string, topic, group string) error {
	partitions, err := topicPartitions(ctx, brokers[0], topic)
	if err != nil {
		return err
	}
	partitionIDs := make([]int, len(partitions))
	lastOffsets := make(map[int]int64, len(partitions))
	for index, partition := range partitions {
		partitionIDs[index] = partition.ID
		connection, err := kafka.DialLeader(ctx, "tcp", brokers[0], topic, partition.ID)
		if err != nil {
			return err
		}
		_, last, readErr := connection.ReadOffsets()
		_ = connection.Close()
		if readErr != nil {
			return readErr
		}
		lastOffsets[partition.ID] = last
	}
	client := &kafka.Client{Addr: kafka.TCP(brokers...)}
	response, err := client.OffsetFetch(ctx, &kafka.OffsetFetchRequest{
		GroupID: group,
		Topics:  map[string][]int{topic: partitionIDs},
	})
	if err != nil {
		return err
	}
	if response.Error != nil {
		return response.Error
	}
	for _, partition := range response.Topics[topic] {
		if partition.Error != nil {
			return partition.Error
		}
		last := lastOffsets[partition.Partition]
		committed := partition.CommittedOffset
		lag := last - committed
		if committed < 0 {
			lag = last
		}
		fmt.Printf("group=%s topic=%s partition=%d committed=%d last=%d lag=%d\n",
			group, topic, partition.Partition, committed, last, lag)
	}
	return nil
}

func compact(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			result = append(result, value)
		}
	}
	return result
}

func topicPartitions(ctx context.Context, broker, topic string) ([]kafka.Partition, error) {
	connection, err := (&kafka.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", broker)
	if err != nil {
		return nil, err
	}
	defer connection.Close()
	partitions, err := connection.ReadPartitions(topic)
	if err != nil {
		return nil, err
	}
	sort.Slice(partitions, func(i, j int) bool { return partitions[i].ID < partitions[j].ID })
	return partitions, nil
}

func printOffsets(ctx context.Context, brokers []string, topic string) error {
	partitions, err := topicPartitions(ctx, brokers[0], topic)
	if err != nil {
		return err
	}
	for _, partition := range partitions {
		connection, err := kafka.DialLeader(ctx, "tcp", brokers[0], topic, partition.ID)
		if err != nil {
			return err
		}
		first, last, readErr := connection.ReadOffsets()
		closeErr := connection.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		fmt.Printf("topic=%s partition=%d first=%d last=%d count=%d\n", topic, partition.ID, first, last, last-first)
	}
	return nil
}

func publish(ctx context.Context, brokers []string, topic, key, file string, allowInvalid bool) error {
	value, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if !allowInvalid && !json.Valid(value) {
		return fmt.Errorf("message file is not valid JSON")
	}
	writer := &kafka.Writer{
		Addr: kafka.TCP(brokers...), Balancer: &kafka.Hash{}, RequiredAcks: kafka.RequireAll,
		Async: false, AllowAutoTopicCreation: false, WriteTimeout: 10 * time.Second,
	}
	defer writer.Close()
	if err := writer.WriteMessages(ctx, kafka.Message{Topic: topic, Key: []byte(key), Value: value}); err != nil {
		return err
	}
	fmt.Printf("published topic=%s key=%s bytes=%d\n", topic, key, len(value))
	return nil
}

func tail(ctx context.Context, brokers []string, topic string, limit int) error {
	partitions, err := topicPartitions(ctx, brokers[0], topic)
	if err != nil {
		return err
	}
	for _, partition := range partitions {
		connection, err := kafka.DialLeader(ctx, "tcp", brokers[0], topic, partition.ID)
		if err != nil {
			return err
		}
		first, last, err := connection.ReadOffsets()
		_ = connection.Close()
		if err != nil {
			return err
		}
		start := last - int64(limit)
		if start < first {
			start = first
		}
		if start >= last {
			continue
		}
		reader := kafka.NewReader(kafka.ReaderConfig{
			Brokers: brokers, Topic: topic, Partition: partition.ID,
			MinBytes: 1, MaxBytes: 8 * 1024 * 1024, MaxWait: time.Second,
		})
		if err := reader.SetOffset(start); err != nil {
			_ = reader.Close()
			return err
		}
		for offset := start; offset < last; offset++ {
			messageCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			message, readErr := reader.ReadMessage(messageCtx)
			cancel()
			if readErr != nil {
				_ = reader.Close()
				return readErr
			}
			headers := make(map[string]string, len(message.Headers))
			for _, header := range message.Headers {
				headers[header.Key] = string(header.Value)
			}
			item := record{
				Topic: message.Topic, Partition: message.Partition, Offset: message.Offset,
				Key: string(message.Key), Headers: headers,
			}
			if json.Valid(message.Value) {
				item.Value = append(json.RawMessage(nil), message.Value...)
			}
			encoded, _ := json.Marshal(item)
			fmt.Println(string(encoded))
		}
		if err := reader.Close(); err != nil {
			return err
		}
	}
	return nil
}

func fatalf(format string, args ...any) {
	_, _ = fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
