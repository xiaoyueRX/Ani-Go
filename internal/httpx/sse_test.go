package httpx

import (
	"bufio"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSSEFrameSurvivesOrdinaryWriteTimeout(t *testing.T) {
	resume := make(chan struct{})
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if err := WriteSSEFrame(w, "data: first\n\n"); err != nil {
			return
		}
		<-resume
		WriteSSEFrame(w, "data: second\n\n")
	}))
	server.Config.WriteTimeout = 30 * time.Millisecond
	server.Start()
	defer server.Close()
	response, err := server.Client().Get(server.URL)
	if err != nil {
		close(resume)
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	first, err := reader.ReadString('\n')
	time.Sleep(2 * server.Config.WriteTimeout)
	close(resume)
	if err != nil || first != "data: first\n" {
		t.Fatalf("首帧内容无效 %q %v", first, err)
	}
	tail, err := io.ReadAll(reader)
	if err != nil || string(tail) != "\ndata: second\n\n" {
		t.Fatalf("续帧内容无效 %q %v", tail, err)
	}
}

type stubSSEWriter struct {
	header      http.Header
	deadlineErr error
	writeErr    error
	flushed     bool
	written     string
}

func (s *stubSSEWriter) Header() http.Header {
	if s.header == nil {
		s.header = make(http.Header)
	}
	return s.header
}

func (s *stubSSEWriter) WriteHeader(int) {}

func (s *stubSSEWriter) Write(p []byte) (int, error) {
	if s.writeErr != nil {
		return 0, s.writeErr
	}
	s.written += string(p)
	return len(p), nil
}

func (s *stubSSEWriter) SetWriteDeadline(time.Time) error {
	return s.deadlineErr
}

func (s *stubSSEWriter) Flush() {
	s.flushed = true
}

func TestWriteSSEFrameErrorPaths(t *testing.T) {
	deadlineErr := errors.New("deadline unsupported custom")
	w1 := &stubSSEWriter{deadlineErr: deadlineErr}
	if err := WriteSSEFrame(w1, "data: x\n\n"); !errors.Is(err, deadlineErr) {
		t.Fatalf("expected deadline error, got %v", err)
	}

	w2 := &stubSSEWriter{writeErr: io.ErrClosedPipe}
	if err := WriteSSEFrame(w2, "data: x\n\n"); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("expected ErrClosedPipe, got %v", err)
	}

	w3 := &stubSSEWriter{deadlineErr: http.ErrNotSupported}
	if err := WriteSSEFrame(w3, "data: ok\n\n"); err != nil {
		t.Fatalf("expected ErrNotSupported to proceed, got %v", err)
	}
	if !w3.flushed || w3.written != "data: ok\n\n" {
		t.Fatalf("expected flushed write, got flushed=%v written=%q", w3.flushed, w3.written)
	}
}
