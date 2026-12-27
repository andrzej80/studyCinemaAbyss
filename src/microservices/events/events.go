package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

const (
	movieTopic   = "movie-events"
	userTopic    = "user-events"
	paymentTopic = "payment-events"
)

type Event struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Payload   any       `json:"payload"`
}

type MovieEvent struct {
	MovieID     int      `json:"movie_id"`
	Title       string   `json:"title"`
	Action      string   `json:"action"`
	UserID      int      `json:"user_id,omitempty"`
	Rating      float64  `json:"rating,omitempty"`
	Genres      []string `json:"genres,omitempty"`
	Description string   `json:"description,omitempty"`
}

type UserEvent struct {
	UserID    int       `json:"user_id"`
	Username  string    `json:"username,omitempty"`
	Email     string    `json:"email,omitempty"`
	Action    string    `json:"action"`
	Timestamp time.Time `json:"timestamp"`
}

type PaymentEvent struct {
	PaymentID  int       `json:"payment_id"`
	UserID     int       `json:"user_id"`
	Amount     *float64  `json:"amount"`
	Status     string    `json:"status"`
	Timestamp  time.Time `json:"timestamp"`
	MethodType string    `json:"method_type,omitempty"`
}

type payload interface {
	validate() error
	// describe возвращает тип события, ID сущности и действие с ней.
	describe() (eventType string, entityID int, action string)
}

func (e *MovieEvent) validate() error {
	if e.MovieID <= 0 || e.Title == "" || e.Action == "" {
		return errors.New("movie_id, title and action are required")
	}
	return nil
}

func (e *UserEvent) validate() error {
	if e.UserID <= 0 || e.Action == "" || e.Timestamp.IsZero() {
		return errors.New("user_id, action and timestamp are required")
	}
	return nil
}

func (e *PaymentEvent) validate() error {
	if e.PaymentID <= 0 || e.UserID <= 0 || e.Amount == nil || e.Status == "" || e.Timestamp.IsZero() {
		return errors.New("payment_id, user_id, amount, status and timestamp are required")
	}
	return nil
}

func (e *MovieEvent) describe() (string, int, string)   { return "movie", e.MovieID, e.Action }
func (e *UserEvent) describe() (string, int, string)    { return "user", e.UserID, e.Action }
func (e *PaymentEvent) describe() (string, int, string) { return "payment", e.PaymentID, e.Status }

func newEvent(p payload) Event {
	eventType, entityID, action := p.describe()
	suffix := make([]byte, 4)
	rand.Read(suffix)
	return Event{
		// Случайный хвост нужен, чтобы два просмотра одного фильма имели разные ID.
		ID:        fmt.Sprintf("%s-%d-%s-%s", eventType, entityID, action, hex.EncodeToString(suffix)),
		Type:      eventType,
		Timestamp: time.Now().UTC(),
		Payload:   p,
	}
}
