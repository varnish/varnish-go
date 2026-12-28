package adm

import (
	"context"
	"errors"
	"testing"
)

const unknownRequest = "101 15      \nUnknown request\n"

func TestAskReturnsStatusError(t *testing.T) {
	conn, _ := pipePeer(t, unknownRequest)
	_, err := conn.Ask(context.Background(), "no.such.command", "-j")
	var statusErr *StatusError
	if !errors.As(err, &statusErr) {
		t.Fatalf("got %v, want a *StatusError", err)
	}
	if statusErr.Status != 101 || statusErr.Command != "no.such.command -j" || statusErr.Message != "Unknown request\n" {
		t.Errorf("got %+v", *statusErr)
	}
	// The text stays what Ask has always returned: callers match on it.
	want := "command: no.such.command -j\nfailed with 101 status and message:\nUnknown request\n"
	if err.Error() != want {
		t.Errorf("got %q, want %q", err.Error(), want)
	}
}

// Every typed method gives the status of a failed command, including those that read the status
// themselves.
func TestTypedMethodsReturnStatusError(t *testing.T) {
	ctx := context.Background()
	calls := []struct {
		name string
		call func(c *Conn) error
	}{
		{"VCLUse", func(c *Conn) error { return c.VCLUse(ctx, "boot") }},
		{"VCLInline", func(c *Conn) error { return c.VCLInline(ctx, "vcl2", "vcl 4.1;", VCLStateAuto) }},
		{"PanicShow", func(c *Conn) error { _, err := c.PanicShow(ctx); return err }},
		{"PanicClear", func(c *Conn) error { return c.PanicClear(ctx, false) }},
		{"ParamReset", func(c *Conn) error { _, err := c.ParamReset(ctx, "vsl_space"); return err }},
		{"Quit", func(c *Conn) error { return c.Quit(ctx) }},
	}
	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			conn, _ := pipePeer(t, unknownRequest)
			err := tc.call(conn)
			var statusErr *StatusError
			if !errors.As(err, &statusErr) || statusErr.Status != 101 {
				t.Errorf("got %v, want a *StatusError with status 101", err)
			}
		})
	}
}
