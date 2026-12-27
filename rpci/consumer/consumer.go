package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"lighthouse-flow-go/rpci"
)

// Consumer reads from a RabbitMQ queue and dispatches each message to
// server.CreateOrAggregateEvent. It reconnects automatically on connection loss.
type Consumer struct {
	url    string
	queue  string
	server *rpci.Server
	conn   *amqp.Connection
	ch     *amqp.Channel
}

func New(url, queue string, server *rpci.Server) *Consumer {
	return &Consumer{url: url, queue: queue, server: server}
}

// Run starts the consumer loop. It reconnects on connection loss until ctx is
// cancelled. Call in a goroutine: go c.Run(ctx)
func (c *Consumer) Run(ctx context.Context) {
	for {
		if err := c.connect(); err != nil {
			log.Printf("consumer: connect failed: %v — retry in 5s", err)
			select {
			case <-time.After(5 * time.Second):
			case <-ctx.Done():
				return
			}
			continue
		}
		log.Printf("consumer: connected, consuming from queue=%s", c.queue)
		if err := c.consume(ctx); err != nil {
			log.Printf("consumer: consume ended: %v — reconnecting", err)
		}
		c.close()
		select {
		case <-ctx.Done():
			return
		default:
		}
	}
}

// connect dials RabbitMQ and opens a channel + declares the queue.
func (c *Consumer) connect() error {
	conn, err := amqp.Dial(c.url)
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	ch, err := conn.Channel()
	if err != nil {
		conn.Close()
		return fmt.Errorf("channel: %w", err)
	}
	// Declare durable, non-exclusive, non-autodelete queue.
	// Safe to call even if the queue already exists with the same settings.
	if _, err := ch.QueueDeclare(c.queue, true, false, false, false, nil); err != nil {
		ch.Close()
		conn.Close()
		return fmt.Errorf("queue declare %q: %w", c.queue, err)
	}
	c.conn = conn
	c.ch = ch
	return nil
}

// consume is the inner message loop. Returns when the channel is closed or ctx
// is cancelled.
func (c *Consumer) consume(ctx context.Context) error {
	deliveries, err := c.ch.Consume(c.queue, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume: %w", err)
	}
	for {
		select {
		case d, ok := <-deliveries:
			if !ok {
				return fmt.Errorf("channel closed")
			}
			c.handle(ctx, d)
		case <-ctx.Done():
			return nil
		}
	}
}

// handle processes a single delivery:
//   - bad JSON or missing event_type → nack + drop (not retryable)
//   - CreateOrAggregateEvent error   → nack + requeue (transient, e.g. DB down)
//   - success                        → ack
func (c *Consumer) handle(ctx context.Context, d amqp.Delivery) {
	var msg map[string]any
	if err := json.Unmarshal(d.Body, &msg); err != nil {
		log.Printf("consumer: bad JSON: %v — dropping", err)
		d.Nack(false, false)
		return
	}

	eventType, _ := msg["event_type"].(string)
	if eventType == "" {
		log.Printf("consumer: missing event_type — dropping message")
		d.Nack(false, false)
		return
	}

	if _, _, err := c.server.CreateOrAggregateEvent(ctx, eventType, msg); err != nil {
		log.Printf("consumer: CreateOrAggregateEvent event_type=%s: %v — requeueing", eventType, err)
		d.Nack(false, true)
		return
	}

	d.Ack(false)
}

// close cleans up the channel and connection.
func (c *Consumer) close() {
	if c.ch != nil {
		c.ch.Close()
		c.ch = nil
	}
	if c.conn != nil {
		c.conn.Close()
		c.conn = nil
	}
}
