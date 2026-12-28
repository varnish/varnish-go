package adm

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"testing"
)

// recordingPeer returns a Conn whose peer answers every command line with an empty 200. The
// returned function closes the connection and gives the lines the peer received.
func recordingPeer(t *testing.T) (*Conn, func() []string) {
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
			if _, err := server.Write([]byte("200 0       \n\n")); err != nil {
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

// varnishd ends a command at a newline and at a carriage return, and ignores what follows a NUL
// byte. An argument holding one of them must be refused before anything is sent, or it could
// add a command of its own.
func TestCommandArgumentsRefuseLineBreaks(t *testing.T) {
	calls := []struct {
		name string
		call func(c *Conn, argument string) error
	}{
		{"Ask", func(c *Conn, argument string) error {
			_, err := c.Ask(context.Background(), "vcl.use", argument)
			return err
		}},
		{"AskRaw", func(c *Conn, argument string) error {
			_, _, err := c.AskRaw(context.Background(), "vcl.use", argument)
			return err
		}},
		{"VCLUse", func(c *Conn, argument string) error {
			return c.VCLUse(context.Background(), argument)
		}},
		{"VCLInline name", func(c *Conn, argument string) error {
			return c.VCLInline(context.Background(), argument, "vcl 4.1;\nbackend default none;\n", VCLStateAuto)
		}},
	}
	for _, argument := range []string{"boot\nstop", "boot\rstop", "boot\x00-old"} {
		for _, tc := range calls {
			t.Run(fmt.Sprintf("%s %q", tc.name, argument), func(t *testing.T) {
				conn, received := recordingPeer(t)
				err := tc.call(conn, argument)
				lines := received()
				if err == nil {
					t.Error("got no error")
				}
				if len(lines) != 0 {
					t.Errorf("peer received %q, want nothing", lines)
				}
			})
		}
	}
}
