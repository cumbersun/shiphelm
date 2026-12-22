package contextsync

import "testing"

func TestNewKafkaPublisherValidatesDestination(t *testing.T) {
	for _, test := range []struct {
		brokers []string
		topic   string
	}{
		{topic: "file"},
		{brokers: []string{""}, topic: "file"},
		{brokers: []string{"127.0.0.1:9092"}},
	} {
		publisher, err := NewKafkaPublisher(test.brokers, test.topic)
		if err == nil {
			_ = publisher.Close()
			t.Fatalf("NewKafkaPublisher(%v, %q) unexpectedly succeeded", test.brokers, test.topic)
		}
	}
}

func TestNewKafkaPublisherDoesNotConnectEagerly(t *testing.T) {
	publisher, err := NewKafkaPublisher([]string{"127.0.0.1:1"}, "context-file")
	if err != nil {
		t.Fatal(err)
	}
	if err := publisher.Close(); err != nil {
		t.Fatal(err)
	}
}
