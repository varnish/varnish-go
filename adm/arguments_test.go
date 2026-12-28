package adm

import (
	"context"
	"fmt"
	"testing"
)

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
				conn, received := pipePeer(t, "200 0       \n\n")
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
