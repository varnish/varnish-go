package adm

import (
	"bufio"
	"net"
	"testing"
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

// pipePeer returns a Conn whose peer answers every command line with answer, a whole message
// such as "200 0       \n\n". The returned function closes the connection and gives the lines
// the peer received.
func pipePeer(t *testing.T, answer string) (*Conn, func() []string) {
	t.Helper()
	client, server := net.Pipe()
	t.Cleanup(func() {
		client.Close()
		server.Close()
	})
	done := make(chan []string, 1)
	go func() {
		var lines []string
		reader := bufio.NewReader(server)
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				done <- lines
				return
			}
			lines = append(lines, line)
			if _, err := server.Write([]byte(answer)); err != nil {
				done <- lines
				return
			}
		}
	}()
	return &Conn{Conn: client}, func() []string {
		client.Close()
		return <-done
	}
}
