package adm

import (
	"context"
	"io"
	"net"
	"runtime"
	"testing"
	"time"
)

// pipeConn returns a Conn whose peer sends data, then closes the connection.
func pipeConn(t *testing.T, data string) *Conn {
	t.Helper()
	client, server := net.Pipe()
	t.Cleanup(func() {
		client.Close()
		server.Close()
	})
	go func() {
		_, _ = server.Write([]byte(data))
		server.Close()
	}()
	return &Conn{Conn: client}
}

func TestReadMessage(t *testing.T) {
	tests := []struct {
		name        string
		data        string
		wantStatus  int
		wantMessage string
	}{
		{name: "body", data: "200 5       \nhello\n", wantStatus: 200, wantMessage: "hello\n"},
		{name: "empty body", data: "200 0       \n\n", wantStatus: 200, wantMessage: "\n"},
		{name: "status other than 200", data: "101 15      \nUnknown request\n", wantStatus: 101, wantMessage: "Unknown request\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, message, err := pipeConn(t, tc.data).ReadMessage(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if status != tc.wantStatus || string(message) != tc.wantMessage {
				t.Errorf("got %d %q, want %d %q", status, message, tc.wantStatus, tc.wantMessage)
			}
		})
	}
}

// varnishd writes the header as "%-3d %-8zd\n": 13 bytes, a three-digit status, a space, the
// length of the body left-aligned in eight characters, a newline. The body is followed by a
// newline. Anything else is refused, without ending the program.
func TestReadMessageRefusesMalformedMessages(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{name: "negative length", data: "200 -5      \n"},
		{name: "length wider than its field", data: "200 99999999999\n"},
		{name: "status wider than its field", data: "2000 5      \nhello\n"},
		{name: "status not a number", data: "20x 5       \nhello\n"},
		{name: "status below 100", data: "099 5       \nhello\n"},
		{name: "length not a number", data: "200 5x      \nhello\n"},
		{name: "length aligned to the right", data: "200        5\nhello\n"},
		{name: "length missing", data: "200         \nhello\n"},
		{name: "header without its newline", data: "200 5       hello\n"},
		{name: "body without its newline", data: "200 5       \nhelloX"},
		{name: "body cut short", data: "200 5       \nhel"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, message, err := pipeConn(t, tc.data).ReadMessage(context.Background())
			if err == nil {
				t.Errorf("got %d %q, want an error", status, message)
			}
		})
	}
}

// A peer that announces a large body and sends little of it must not make the client
// allocate the announced size.
func TestReadMessageAllocatesWhatArrives(t *testing.T) {
	conn := pipeConn(t, "200 99999999\n0123456789")
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, _, err := conn.ReadMessage(context.Background())
	runtime.ReadMemStats(&after)
	if err == nil {
		t.Fatal("got no error for a body cut short")
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 1<<20 {
		t.Errorf("allocated %d bytes for a body of 10 bytes, want less than 1 MiB", allocated)
	}
}

// Accept reads the first message before authentication: a malformed one must come back as an
// error, so that whoever can connect to the listener cannot end the program.
func TestAcceptMalformedFirstMessage(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		peer, err := net.Dial("tcp", listener.Addr().String())
		if err != nil {
			return
		}
		defer peer.Close()
		_, _ = peer.Write([]byte("107 -5      \n"))
		_, _ = io.Copy(io.Discard, peer)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := Accept(ctx, listener, "/nonexistent/secret")
	if err == nil {
		conn.Close()
		t.Fatal("got a connection, want an error")
	}
}
