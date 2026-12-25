package transcribe

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/go-cmp/cmp"
)

// startLocalTranscriber serves handle as a stand-in for the local transcriber
// and returns a client connected to it.
func startLocalTranscriber(t *testing.T, handle func(ctx context.Context, conn *websocket.Conn, r *http.Request)) *LocalClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept: %v", err)
			return
		}
		defer func() { _ = conn.CloseNow() }()
		handle(r.Context(), conn, r)
	}))
	t.Cleanup(server.Close)
	return NewLocal(LocalConfig{
		URL:         strings.Replace(server.URL, "http", "ws", 1),
		MaxSpeakers: 4,
		Logger:      slog.New(slog.DiscardHandler),
	})
}

// receiveUntilEnd returns the audio received before the end-of-audio message.
func receiveUntilEnd(ctx context.Context, t *testing.T, conn *websocket.Conn) string {
	t.Helper()
	var audio strings.Builder
	for {
		kind, message, err := conn.Read(ctx)
		if err != nil {
			t.Errorf("read: %v", err)
			return ""
		}
		if kind == websocket.MessageText {
			if string(message) != "end" {
				t.Errorf("text message = %q, want end", message)
			}
			return audio.String()
		}
		audio.Write(message)
	}
}

func TestLocalClientDeliversCaptionsSentAfterTheAudioEnds(t *testing.T) {
	t.Parallel()

	client := startLocalTranscriber(t, func(ctx context.Context, conn *websocket.Conn, r *http.Request) {
		if got := r.URL.Query().Get("max_speakers"); got != "4" {
			t.Errorf("max_speakers = %q, want 4", got)
		}
		if audio := receiveUntilEnd(ctx, t, conn); audio != "onetwo" {
			t.Errorf("audio = %q, want onetwo", audio)
		}
		_ = wsjson.Write(ctx, conn, map[string]any{"text": "Le chômage", "speaker": "", "start_ms": 100, "end_ms": 900, "final": false})
		_ = wsjson.Write(ctx, conn, map[string]any{"text": "Le chômage baisse.", "speaker": "B", "start_ms": 100, "end_ms": 1500, "final": true})
		_ = conn.Close(websocket.StatusNormalClosure, "")
	})

	chunks := make(chan []byte, 2)
	chunks <- []byte("one")
	chunks <- []byte("two")
	close(chunks)
	events, err := client.TranscribeStream(t.Context(), chunks, Options{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}
	var got []TranscriptEvent
	for event := range events {
		got = append(got, event)
	}

	want := []TranscriptEvent{
		{Segment: Segment{Text: "Le chômage", Start: 100 * time.Millisecond, End: 900 * time.Millisecond}},
		{Segment: Segment{Text: "Le chômage baisse.", Speaker: "B", Start: 100 * time.Millisecond, End: 1500 * time.Millisecond}, Final: true},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("events mismatch (-want +got):\n%s", diff)
	}
}

func TestLocalClientStopsWhenTheSessionIsCanceled(t *testing.T) {
	t.Parallel()

	client := startLocalTranscriber(t, func(ctx context.Context, conn *websocket.Conn, _ *http.Request) {
		_, _, _ = conn.Read(ctx)
	})
	ctx, cancel := context.WithCancel(t.Context())
	events, err := client.TranscribeStream(ctx, make(chan []byte), Options{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}

	cancel()

	select {
	case _, open := <-events:
		if open {
			t.Error("got an event after cancellation")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("events channel still open after cancellation")
	}
}

func TestLocalClientEndsTheStreamWhenTheTranscriberStops(t *testing.T) {
	t.Parallel()

	client := startLocalTranscriber(t, func(context.Context, *websocket.Conn, *http.Request) {})
	events, err := client.TranscribeStream(t.Context(), make(chan []byte), Options{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}

	select {
	case <-events:
	case <-time.After(5 * time.Second):
		t.Fatal("events channel still open after the transcriber stopped")
	}
}

func TestLocalClientReportsAnUnreachableTranscriber(t *testing.T) {
	t.Parallel()

	client := NewLocal(LocalConfig{URL: "ws://127.0.0.1:1", Logger: slog.New(slog.DiscardHandler)})

	_, err := client.TranscribeStream(t.Context(), nil, Options{})

	if err == nil || !strings.Contains(err.Error(), "is it running?") {
		t.Fatalf("err = %v, want a hint that the transcriber is not running", err)
	}
}
