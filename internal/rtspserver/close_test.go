package rtspserver

import (
	"io"
	"net"
	"testing"
	"time"
)

type delayedListener struct {
	net.Listener
	entered, resume chan struct{}
	socket          net.Conn
}

func (l *delayedListener) Accept() (net.Conn, error) {
	if l.socket == nil {
		return nil, net.ErrClosed
	}
	close(l.entered)
	<-l.resume
	c := l.socket
	l.socket = nil
	return c, nil
}
func TestLateAccept(t *testing.T) {
	base, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	defer b.Close()
	l := &delayedListener{base, make(chan struct{}), make(chan struct{}), a}
	var s Server
	done := make(chan error, 1)
	go func() { done <- s.Serve(l) }()
	<-l.entered
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	close(l.resume)
	<-done
	b.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := b.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("late socket still open: %v", err)
	}
}
