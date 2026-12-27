package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

const publishTimeout = 8 * time.Second

type publisher interface {
	Publish(ctx context.Context, topic string, entityID int, event Event) (partition int32, offset int64, err error)
}

type eventResponse struct {
	Status    string `json:"status"`
	Partition int32  `json:"partition"`
	Offset    int64  `json:"offset"`
	Event     Event  `json:"event"`
}

func newRouter(p publisher) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/events/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"status": true})
	})
	mux.HandleFunc("POST /api/events/movie", handleEvent(p, movieTopic, func() payload { return &MovieEvent{} }))
	mux.HandleFunc("POST /api/events/user", handleEvent(p, userTopic, func() payload { return &UserEvent{} }))
	mux.HandleFunc("POST /api/events/payment", handleEvent(p, paymentTopic, func() payload { return &PaymentEvent{} }))
	return mux
}

func handleEvent(p publisher, topic string, newPayload func() payload) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body := newPayload()
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}
		if err := body.validate(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), publishTimeout)
		defer cancel()

		event := newEvent(body)
		_, entityID, _ := body.describe()
		partition, offset, err := p.Publish(ctx, topic, entityID, event)
		if err != nil {
			log.Printf("publish to %s failed: %v", topic, err)
			writeError(w, http.StatusInternalServerError, "failed to publish event")
			return
		}
		writeJSON(w, http.StatusCreated, eventResponse{Status: "success", Partition: partition, Offset: offset, Event: event})
	}
}

func writeError(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(body)
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	brokers := strings.Split(getEnv("KAFKA_BROKERS", "localhost:9092"), ",")
	broker, err := NewBroker(brokers)
	if err != nil {
		log.Fatal(err)
	}

	var consumer sync.WaitGroup
	consumer.Add(1)
	go func() {
		defer consumer.Done()
		broker.Consume(ctx)
	}()

	port := getEnv("PORT", "8082")
	server := &http.Server{Addr: ":" + port, Handler: newRouter(broker), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		log.Printf("Starting events service on port %s, kafka brokers: %v", port, brokers)
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	<-ctx.Done()
	log.Println("Shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), publishTimeout)
	defer cancel()
	server.Shutdown(shutdownCtx)
	consumer.Wait()
	broker.Close()
}
