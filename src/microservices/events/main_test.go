package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakePublisher struct {
	topic string
	err   error
}

func (f *fakePublisher) Publish(_ context.Context, topic string, _ int, _ Event) (int32, int64, error) {
	f.topic = topic
	return 0, 42, f.err
}

func send(p publisher, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	newRouter(p).ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w
}

func TestCreateEvents(t *testing.T) {
	for _, tc := range []struct{ path, body, topic, eventType string }{
		{"/api/events/movie", `{"movie_id":1,"title":"Inception","action":"viewed","user_id":1}`, movieTopic, "movie"},
		{"/api/events/user", `{"user_id":1,"action":"logged_in","timestamp":"2023-01-15T14:30:00Z"}`, userTopic, "user"},
		{"/api/events/payment", `{"payment_id":1,"user_id":1,"amount":0,"status":"completed","timestamp":"2023-01-15T14:30:00Z"}`, paymentTopic, "payment"},
	} {
		p := &fakePublisher{}
		w := send(p, "POST", tc.path, tc.body)
		var resp eventResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if w.Code != 201 || resp.Status != "success" || resp.Offset != 42 || resp.Event.Type != tc.eventType || resp.Event.ID == "" {
			t.Errorf("%s: got %d %s", tc.path, w.Code, w.Body)
		}
		if p.topic != tc.topic {
			t.Errorf("%s: published to %q, want %q", tc.path, p.topic, tc.topic)
		}
	}
}

func TestInvalidRequests(t *testing.T) {
	for _, tc := range []struct{ path, body string }{
		{"/api/events/movie", `not json`},
		{"/api/events/movie", `{"movie_id":1}`},
		{"/api/events/user", `{"user_id":1,"action":"logged_in"}`},
		{"/api/events/payment", `{"payment_id":1,"user_id":1,"status":"completed","timestamp":"2023-01-15T14:30:00Z"}`},
	} {
		p := &fakePublisher{}
		if w := send(p, "POST", tc.path, tc.body); w.Code != 400 || p.topic != "" {
			t.Errorf("%s %s: got %d, topic %q", tc.path, tc.body, w.Code, p.topic)
		}
	}
}

func TestKafkaFailure(t *testing.T) {
	w := send(&fakePublisher{err: errors.New("no broker")}, "POST", "/api/events/movie", `{"movie_id":1,"title":"a","action":"viewed"}`)
	if w.Code != 500 {
		t.Fatalf("got %d", w.Code)
	}
}
