package main

import (
	"context"
	"encoding/json"
	"log"
	"strconv"

	"github.com/twmb/franz-go/pkg/kgo"
)

const consumerGroup = "events-service"

type Broker struct {
	client *kgo.Client
}

func NewBroker(brokers []string) (*Broker, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.AllowAutoTopicCreation(),
		kgo.ConsumerGroup(consumerGroup),
		kgo.ConsumeTopics(movieTopic, userTopic, paymentTopic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
	)
	if err != nil {
		return nil, err
	}
	return &Broker{client: client}, nil
}

func (b *Broker) Publish(ctx context.Context, topic string, entityID int, event Event) (int32, int64, error) {
	value, err := json.Marshal(event)
	if err != nil {
		return 0, 0, err
	}
	record, err := b.client.ProduceSync(ctx, &kgo.Record{
		Topic: topic,
		Key:   []byte(strconv.Itoa(entityID)),
		Value: value,
	}).First()
	if err != nil {
		return 0, 0, err
	}
	log.Printf("produced topic=%s partition=%d offset=%d id=%s", topic, record.Partition, record.Offset, event.ID)
	return record.Partition, record.Offset, nil
}

func (b *Broker) Consume(ctx context.Context) {
	for {
		fetches := b.client.PollFetches(ctx)
		if ctx.Err() != nil || fetches.IsClientClosed() {
			return
		}
		fetches.EachError(func(topic string, partition int32, err error) {
			log.Printf("consume error topic=%s partition=%d: %v", topic, partition, err)
		})
		fetches.EachRecord(func(r *kgo.Record) {
			var event Event
			if err := json.Unmarshal(r.Value, &event); err != nil {
				log.Printf("skipped invalid message topic=%s partition=%d offset=%d: %v", r.Topic, r.Partition, r.Offset, err)
				return
			}
			log.Printf("consumed topic=%s partition=%d offset=%d type=%s id=%s payload=%v",
				r.Topic, r.Partition, r.Offset, event.Type, event.ID, event.Payload)
		})
	}
}

func (b *Broker) Close() { b.client.Close() }
