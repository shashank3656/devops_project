package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync/atomic"
	"time"
)

// Emails and outgoing webhooks are saved first and removed from the queue only after they were sent.
// A message is tried three times. After that it waits for a person on Delivery retries.
const (
	messageLongestTries = 3
	messageSendingLimit = 5 * time.Minute
	messageBatch        = 5
)

var messageWaits = []time.Duration{time.Minute, 5 * time.Minute}

// errMessageNotNeeded is for a message whose webhook was deleted or turned off.
var errMessageNotNeeded = errors.New("This webhook was deleted or turned off.")

var (
	messagesSending atomic.Int32
	messageAdded    = make(chan struct{}, 1)
	deliverMessage  = sendQueuedMessage // replaceable in tests
)

type outboundMessage struct {
	ID      int64
	Kind    string
	Payload string
	Tries   int
}

func saveOutboundMessage(kind string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := execContext(`INSERT INTO outbound_messages (kind, payload) VALUES ($1, $2)`, kind, string(body)); err != nil {
		return err
	}
	select {
	case messageAdded <- struct{}{}:
	default:
	}
	return nil
}

func startMessageSender() {
	go func() {
		for !apiStopping.Load() {
			sent, err := sendWaitingMessages()
			if err != nil {
				log.Printf("[Messages] %v", err)
			}
			if sent == messageBatch {
				continue
			}
			select {
			case <-messageAdded:
			case <-time.After(5 * time.Second):
			}
		}
	}()
}

// sendWaitingMessages claims a few messages and sends them. Two copies of the API never claim the same one.
func sendWaitingMessages() (int, error) {
	if DB == nil || apiStopping.Load() {
		return 0, nil
	}
	messages, err := claimMessages()
	if err != nil {
		return 0, err
	}
	for _, message := range messages {
		if apiStopping.Load() {
			break // The rest is handed back.
		}
		messagesSending.Add(1)
		if err := finishMessage(message, deliverMessage(message)); err != nil {
			log.Printf("[Messages] save the result of %d: %v", message.ID, err)
		}
		messagesSending.Add(-1)
	}
	return len(messages), nil
}

func claimMessages() ([]outboundMessage, error) {
	rows, cancel, err := queryRowsWithTimeout(`
		UPDATE outbound_messages SET state = 'sending', tries = tries + 1, sender = $1, sending_until = NOW() + $2 * INTERVAL '1 second'
		WHERE id IN (
			SELECT id FROM outbound_messages
			WHERE (state = 'waiting' AND next_try_at <= NOW()) OR (state = 'sending' AND sending_until < NOW())
			ORDER BY id LIMIT $3 FOR UPDATE SKIP LOCKED)
		RETURNING id, kind, payload, tries`, messageSenderName, int(messageSendingLimit.Seconds()), messageBatch)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []outboundMessage{}
	for rows.Next() {
		var message outboundMessage
		if err := rows.Scan(&message.ID, &message.Kind, &message.Payload, &message.Tries); err != nil {
			return nil, err
		}
		out = append(out, message)
	}
	return out, rows.Err()
}

func finishMessage(message outboundMessage, sendErr error) error {
	if sendErr == nil || errors.Is(sendErr, errMessageNotNeeded) {
		state := "sent"
		if sendErr != nil {
			state = "not_needed"
		}
		// The text is not needed any more, and it can hold personal details.
		_, err := execContext(`UPDATE outbound_messages SET state = $2, payload = '', last_error = '', finished_at = NOW() WHERE id = $1`, message.ID, state)
		return err
	}
	log.Printf("[Messages] %s %d, try %d: %v", message.Kind, message.ID, message.Tries, sendErr)
	if message.Tries < messageLongestTries {
		wait := messageWaits[min(max(message.Tries, 1), len(messageWaits))-1]
		_, err := execContext(`UPDATE outbound_messages SET state = 'waiting', last_error = $2, next_try_at = NOW() + $3 * INTERVAL '1 second' WHERE id = $1`,
			message.ID, sendErr.Error(), int(wait.Seconds()))
		return err
	}
	if err := saveDeliveryFailure(message, sendErr); err != nil {
		return err // Still "sending", so it is tried again when the time limit passes.
	}
	_, err := execContext(`UPDATE outbound_messages SET state = 'failed', payload = '', last_error = $2, finished_at = NOW() WHERE id = $1`, message.ID, sendErr.Error())
	return err
}

func saveDeliveryFailure(message outboundMessage, sendErr error) error {
	target := ""
	switch message.Kind {
	case "webhook":
		var job WebhookJob
		if json.Unmarshal([]byte(message.Payload), &job) == nil {
			target = job.URL
		}
	case "notification_email":
		var job NotificationEmailJob
		if json.Unmarshal([]byte(message.Payload), &job) == nil {
			if user, err := GetUserByID(job.UserID); err == nil && user != nil {
				target = user.Email
			}
		}
	}
	_, err := execContext(`INSERT INTO ops_delivery_failures (job_type, target, payload, error_message, status) VALUES ($1, $2, $3, $4, 'open')`,
		message.Kind, target, message.Payload, sendErr.Error())
	return err
}

func sendQueuedMessage(message outboundMessage) error {
	switch message.Kind {
	case "notification_email":
		var job NotificationEmailJob
		if err := json.Unmarshal([]byte(message.Payload), &job); err != nil {
			return err
		}
		return sendNotificationEmail(job)
	case "webhook":
		var job WebhookJob
		if err := json.Unmarshal([]byte(message.Payload), &job); err != nil {
			return err
		}
		return executeWebhookJob(job)
	}
	return fmt.Errorf("unknown message type %q", message.Kind)
}

func sendNotificationEmail(job NotificationEmailJob) error {
	user, err := GetUserByID(job.UserID)
	if err != nil {
		return err
	}
	if user == nil || user.Email == "" {
		return errors.New("email recipient not available")
	}
	return SendEmail(user.Email, job.Subject, job.Body)
}

// handBackMessages lets another copy send at once what this copy claimed and did not send.
func handBackMessages() {
	if DB == nil {
		return
	}
	if _, err := execContext(`UPDATE outbound_messages SET state = 'waiting', tries = GREATEST(tries - 1, 0), next_try_at = NOW() WHERE state = 'sending' AND sender = $1`, messageSenderName); err != nil {
		log.Printf("[Messages] hand back: %v", err)
	}
}

// messageSenderName tells the copies of the API apart.
var messageSenderName = func() string {
	name, err := generateInboundWebhookSecret()
	if err != nil {
		return fmt.Sprintf("sender-%d", time.Now().UnixNano())
	}
	return name[:16]
}()
