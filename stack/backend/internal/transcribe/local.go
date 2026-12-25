package transcribe

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// localEndOfAudio tells the local transcriber that no audio follows, so it
// transcribes what it still holds and closes the session.
const localEndOfAudio = "end"

// localCaption is one message from the local transcriber (stack/ml/transcriber).
type localCaption struct {
	Text    string `json:"text"`
	Speaker string `json:"speaker"`
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
	Final   bool   `json:"final"`
}

func (c localCaption) event() TranscriptEvent {
	return TranscriptEvent{
		Segment: Segment{Start: millis(c.StartMs), End: millis(c.EndMs), Text: c.Text, Speaker: c.Speaker},
		Final:   c.Final,
	}
}

// LocalConfig configures a LocalClient. MaxSpeakers, when positive, caps how
// many distinct voices a session may label. Logger defaults to slog.Default.
type LocalConfig struct {
	URL         string
	MaxSpeakers int
	Logger      *slog.Logger
}

// LocalClient streams audio to the transcriber running on this machine, so no
// audio leaves it and no provider account is needed.
type LocalClient struct {
	cfg LocalConfig
}

// NewLocal builds a LocalClient from cfg.
func NewLocal(cfg LocalConfig) *LocalClient {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &LocalClient{cfg: cfg}
}

// TranscribeStream sends audio chunks to the local transcriber and emits its
// captions. The returned channel closes once every caption is delivered after
// chunks closes, or as soon as ctx is canceled or the connection is lost. The
// spoken language is detected by the model, so Options.Language is unused.
func (c *LocalClient) TranscribeStream(ctx context.Context, chunks <-chan []byte, _ Options) (<-chan TranscriptEvent, error) {
	conn, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	events := make(chan TranscriptEvent)
	go c.runSession(ctx, conn, chunks, events)
	return events, nil
}

func (c *LocalClient) dial(ctx context.Context) (*websocket.Conn, error) {
	endpoint, err := url.Parse(c.cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("local transcriber: parse url: %w", err)
	}
	if c.cfg.MaxSpeakers > 0 {
		endpoint.RawQuery = url.Values{"max_speakers": {strconv.Itoa(c.cfg.MaxSpeakers)}}.Encode()
	}
	conn, resp, err := websocket.Dial(ctx, endpoint.String(), nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("local transcriber: connect to %s (is it running?): %w", endpoint.Host, err)
	}
	return conn, nil
}

// runSession sends audio and receives captions at the same time. The session
// lasts until the last caption; canceling then stops any audio still being sent.
func (c *LocalClient) runSession(ctx context.Context, conn *websocket.Conn, chunks <-chan []byte, events chan<- TranscriptEvent) {
	defer close(events)
	defer func() { _ = conn.CloseNow() }()
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	go func() {
		if err := sendAudio(sessionCtx, conn, chunks); err != nil && sessionCtx.Err() == nil {
			c.cfg.Logger.ErrorContext(sessionCtx, "local transcriber: send audio", slog.Any("err", err))
		}
	}()
	c.receiveCaptions(sessionCtx, conn, events)
}

// sendAudio forwards chunks until they end, then says so.
func sendAudio(ctx context.Context, conn *websocket.Conn, chunks <-chan []byte) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case chunk, ok := <-chunks:
			if !ok {
				return conn.Write(ctx, websocket.MessageText, []byte(localEndOfAudio))
			}
			if err := conn.Write(ctx, websocket.MessageBinary, chunk); err != nil {
				return err
			}
		}
	}
}

func (c *LocalClient) receiveCaptions(ctx context.Context, conn *websocket.Conn, events chan<- TranscriptEvent) {
	for {
		var caption localCaption
		if err := wsjson.Read(ctx, conn, &caption); err != nil {
			if ctx.Err() == nil && !isNormalClose(err) {
				c.cfg.Logger.ErrorContext(ctx, "local transcriber: receive captions", slog.Any("err", err))
			}
			return
		}
		select {
		case <-ctx.Done():
			return
		case events <- caption.event():
		}
	}
}
