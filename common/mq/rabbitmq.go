package mq

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"sync"
	"time"

	"demotest/common/config"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	ExchangeName         = "douyin.events"
	ExchangeType         = "topic"
	QueueName            = "douyin.count.events"
	VideoQueueName       = "douyin.video.process"
	DeadLetterExchange   = "douyin.dlx"
	DeadLetterQueue      = "douyin.dead.queue"
	DeadLetterRoutingKey = "dead"
	CountConsumerTag     = "base-service-count-consumer"
	VideoConsumerTag     = "base-service-video-consumer"
	dialTimeout          = 3 * time.Second
	reconnectInterval    = 3 * time.Second
)

var (
	pubMu   sync.Mutex
	pubConn *amqp.Connection
	pubCh   *amqp.Channel
)

func dial() (*amqp.Connection, error) {
	return amqp.DialConfig(config.RabbitMQURL, amqp.Config{
		Heartbeat: 10 * time.Second,
		Dial: func(network, addr string) (net.Conn, error) {
			return net.DialTimeout(network, addr, dialTimeout)
		},
	})
}

// declareTopology 声明持久化交换机、队列、绑定关系以及死信队列；重复声明幂等。
func declareTopology(ch *amqp.Channel) error {
	if err := ch.ExchangeDeclare(ExchangeName, ExchangeType, true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.ExchangeDeclare(DeadLetterExchange, "direct", true, false, false, false, nil); err != nil {
		return err
	}
	queueArgs := amqp.Table{
		"x-dead-letter-exchange":    DeadLetterExchange,
		"x-dead-letter-routing-key": DeadLetterRoutingKey,
	}
	if _, err := ch.QueueDeclare(QueueName, true, false, false, false, queueArgs); err != nil {
		return err
	}
	for _, key := range []string{"favorite.#", "comment.#", "follow.#"} {
		if err := ch.QueueBind(QueueName, key, ExchangeName, false, nil); err != nil {
			return err
		}
	}
	if _, err := ch.QueueDeclare(VideoQueueName, true, false, false, false, queueArgs); err != nil {
		return err
	}
	if err := ch.QueueBind(VideoQueueName, EventVideoProcess, ExchangeName, false, nil); err != nil {
		return err
	}
	if _, err := ch.QueueDeclare(DeadLetterQueue, true, false, false, false, nil); err != nil {
		return err
	}
	return ch.QueueBind(DeadLetterQueue, DeadLetterRoutingKey, DeadLetterExchange, false, nil)
}

func resetPublisherLocked() {
	if pubCh != nil {
		_ = pubCh.Close()
		pubCh = nil
	}
	if pubConn != nil {
		_ = pubConn.Close()
		pubConn = nil
	}
}

func ensurePublisherLocked() error {
	if pubConn != nil && !pubConn.IsClosed() && pubCh != nil && !pubCh.IsClosed() {
		return nil
	}
	resetPublisherLocked()
	conn, err := dial()
	if err != nil {
		return err
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return err
	}
	if err := ch.Confirm(false); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return err
	}
	if err := declareTopology(ch); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return err
	}
	pubConn = conn
	pubCh = ch
	return nil
}

// PublishEvent 向 RabbitMQ 发布一条持久化事件，并等待 Publisher Confirm。
func PublishEvent(ctx context.Context, ev Event) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if ev.EventID == "" {
		ev.EventID = NewEventID()
	}
	if ev.CreatedAt == 0 {
		ev.CreatedAt = time.Now().UnixMilli()
	}
	body, err := json.Marshal(ev)
	if err != nil {
		return err
	}

	pubMu.Lock()
	defer pubMu.Unlock()
	if err := ensurePublisherLocked(); err != nil {
		return err
	}
	confirm, err := pubCh.PublishWithDeferredConfirmWithContext(
		ctx,
		ExchangeName,
		ev.EventType,
		false,
		false,
		amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			Timestamp:    time.Now(),
			Body:         body,
		},
	)
	if err != nil {
		resetPublisherLocked()
		return err
	}
	acked, err := confirm.WaitContext(ctx)
	if err != nil {
		resetPublisherLocked()
		return err
	}
	if !acked {
		return errors.New("rabbitmq broker nacked message")
	}
	return nil
}

// Close 关闭发布者连接（进程退出时调用）。
func Close() {
	pubMu.Lock()
	defer pubMu.Unlock()
	resetPublisherLocked()
}

// Handler 处理一条消费到的事件；返回 error 会触发重试/死信。
type Handler func(ctx context.Context, ev Event) error

// RunConsumer 常驻消费指定队列；prefetch 控制单个消费者最多未 ACK 的消息数（也限制并发处理数）。
// 断线自动重连，ctx 取消后优雅结束。
func RunConsumer(ctx context.Context, queueName, consumerTag string, prefetch int, handler Handler) error {
	for {
		if ctx.Err() != nil {
			return nil
		}
		if err := consumeOnce(ctx, queueName, consumerTag, prefetch, handler); err != nil && ctx.Err() == nil {
			log.Printf("MQ 消费者[%s]连接异常，%s 后重连: %v", consumerTag, reconnectInterval, err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(reconnectInterval):
		}
	}
}

func consumeOnce(ctx context.Context, queueName, consumerTag string, prefetch int, handler Handler) error {
	conn, err := dial()
	if err != nil {
		return err
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	defer ch.Close()

	if err := declareTopology(ch); err != nil {
		return err
	}
	if prefetch <= 0 {
		prefetch = 1
	}
	if err := ch.Qos(prefetch, 0, false); err != nil {
		return err
	}
	deliveries, err := ch.Consume(queueName, consumerTag, false, false, false, false, nil)
	if err != nil {
		return err
	}

	var wg sync.WaitGroup
	defer wg.Wait()

	for {
		select {
		case <-ctx.Done():
			_ = ch.Cancel(consumerTag, false)
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return errors.New("rabbitmq delivery channel closed")
			}
			wg.Add(1)
			go func(delivery amqp.Delivery) {
				defer wg.Done()
				handleDelivery(ctx, delivery, handler)
			}(d)
		}
	}
}

func handleDelivery(ctx context.Context, d amqp.Delivery, handler Handler) {
	var ev Event
	if err := json.Unmarshal(d.Body, &ev); err != nil {
		log.Printf("MQ 消息 JSON 解析失败，投递到死信队列: %v body=%s", err, string(d.Body))
		_ = d.Nack(false, false)
		return
	}

	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		lastErr = handler(ctx, ev)
		if lastErr == nil {
			break
		}
		log.Printf("MQ 事件处理失败 type=%s event_id=%s attempt=%d: %v", ev.EventType, ev.EventID, attempt, lastErr)
		select {
		case <-ctx.Done():
		case <-time.After(time.Duration(attempt) * 300 * time.Millisecond):
		}
		if ctx.Err() != nil {
			break
		}
	}
	if lastErr != nil {
		log.Printf("MQ 事件多次重试失败，进入死信队列 type=%s event_id=%s: %v", ev.EventType, ev.EventID, lastErr)
		_ = d.Nack(false, false)
		return
	}
	if err := d.Ack(false); err != nil {
		log.Printf("MQ ACK 失败 type=%s event_id=%s: %v", ev.EventType, ev.EventID, err)
	}
}
