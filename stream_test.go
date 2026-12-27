package requests

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type streamTransport func(*http.Request) (*http.Response, error)

func (f streamTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestStreamChunks(t *testing.T) {
	reader := strings.NewReader("firstsecond")
	source := &trackedBody{Reader: reader}
	var ctx context.Context
	client := NewClient(WithTransport(streamTransport(func(req *http.Request) (*http.Response, error) {
		ctx = req.Context()
		return &http.Response{StatusCode: 200, Body: source}, nil
	})))
	resp, err := client.Get("http://example.test", Stream(true), Timeout(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	body := resp.Raw()
	if body == nil || resp.Bytes() != nil || ctx.Err() != nil || source.closed || reader.Len() != len("firstsecond") {
		t.Fatal("expected a live, unbuffered response")
	}
	for _, chunk := range []string{"first", "second"} {
		buf := make([]byte, len(chunk))
		if _, err := io.ReadFull(body, buf); err != nil || string(buf) != chunk {
			t.Fatalf("read %q, %v", buf, err)
		}
	}
	if err := body.Close(); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != context.Canceled {
		t.Fatal("Close did not release the timeout")
	}
	if !source.closed {
		t.Fatal("Close did not close the underlying body")
	}
}

type trackedBody struct {
	io.Reader
	closed bool
}

func (b *trackedBody) Close() error {
	b.closed = true
	return nil
}

func TestStreamBufferedResponses(t *testing.T) {
	for _, status := range []int{200, 400} {
		body := &trackedBody{Reader: strings.NewReader("message")}
		client := NewClient(WithTransport(streamTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: body}, nil
		})))
		var options []Option
		var text string
		if status == 400 {
			options = append(options, Stream(true))
		} else {
			options = append(options, ToText(&text))
		}
		resp, err := client.Get("http://example.test", options...)
		if status == 400 && (err == nil || err.Error() != "Bad Request message") {
			t.Fatalf("unexpected HTTP error: %v", err)
		}
		if status == 200 && (err != nil || text != "message") {
			t.Fatalf("unexpected text %q, %v", text, err)
		}
		if resp == nil || resp.Raw() != nil || resp.Text() != "message" || !body.closed {
			t.Fatalf("status %d: expected buffered and closed body", status)
		}
	}
}

func TestStreamConflicts(t *testing.T) {
	client := NewClient(WithTransport(streamTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("sent incompatible request")
		return nil, nil
	})))
	var s string
	for _, option := range []Option{ToText(&s), ToJSON(&s), Dump(nil, &s)} {
		if _, err := client.Get("http://example.test", Stream(true), option); err == nil {
			t.Fatal("expected conflicting options error")
		}
	}
}

func TestStreamContext(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		select {
		case <-req.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		name string
		want error
	}{
		{"cancel", context.Canceled},
		{"timeout", context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			resp, err := NewClient().Get(server.URL, Context(ctx), Timeout(time.Second), Stream(true))
			if err != nil {
				t.Fatal(err)
			}
			body := resp.Raw()
			if body == nil {
				t.Fatal("expected a stream")
			}
			defer func() { _ = body.Close() }()
			if tc.want == context.Canceled {
				cancel()
			}
			if _, err := io.ReadAll(body); !errors.Is(err, tc.want) {
				t.Fatalf("read error = %v, want %v", err, tc.want)
			}
		})
	}
}
