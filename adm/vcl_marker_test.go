package adm

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

// inlineMarker runs VCLInline against a peer that reads the heredoc and
// answers 200, and returns the marker the command carried.
func inlineMarker(t *testing.T, vcl string) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	markers := make(chan string, 1)
	go func() {
		reader := bufio.NewReader(server)
		first, err := reader.ReadString('\n')
		fields := strings.Fields(first)
		if err != nil || len(fields) < 2 || fields[len(fields)-2] != "<<" {
			markers <- ""
			return
		}
		marker := fields[len(fields)-1]
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				markers <- ""
				return
			}
			if strings.TrimRight(line, "\r\n") == marker {
				break
			}
		}
		markers <- marker
		fmt.Fprintf(server, "%-3d %-8d\n\n", 200, 0)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn := &Conn{Conn: client}
	if err := conn.VCLInline(ctx, "test", vcl, VCLStateAuto); err != nil {
		t.Fatalf("VCLInline: %v", err)
	}
	return <-markers
}

// TestVCLInlineMarkerIsNotDerivedFromTheSource checks that the heredoc marker
// cannot be predicted from the VCL. varnishd ends a heredoc at the first
// occurrence of its marker followed by a line break, so a source that holds
// its own marker would have the rest of it run as CLI commands.
func TestVCLInlineMarkerIsNotDerivedFromTheSource(t *testing.T) {
	vcl := "vcl 4.1;\nbackend default none;\n"
	first, second := inlineMarker(t, vcl), inlineMarker(t, vcl)
	if first == "" || first == second {
		t.Fatalf("two loads of the same VCL used the markers %q and %q; the marker must not depend on the source", first, second)
	}
}
