package adm

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// cliAddressLine is a line of the -T segment of a working directory, in the shape varnishd gives it.
func cliAddressLine(addrPort netip.AddrPort) string {
	return fmt.Sprintf("%s %d\n", addrPort.Addr(), addrPort.Port())
}

// varnishadm uses $VARNISH_DEFAULT_N when it is set and not empty (Varnish Cache), else
// "varnishd" (Varnish Cache), and Varnish Enterprise 6.0 uses the host name.
func TestDefaultNames(t *testing.T) {
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"varnishd", hostname}
	if hostname == "varnishd" {
		want = want[:1]
	}
	t.Setenv("VARNISH_DEFAULT_N", "")
	if got := defaultNames(); !slices.Equal(got, want) {
		t.Errorf("with VARNISH_DEFAULT_N empty: got %q, want %q", got, want)
	}
	t.Setenv("VARNISH_DEFAULT_N", "foo")
	if got := defaultNames(); !slices.Equal(got, []string{"foo"}) {
		t.Errorf(`with VARNISH_DEFAULT_N=foo: got %q, want ["foo"]`, got)
	}
}

func TestConnectDefaultFromEnvironment(t *testing.T) {
	ctx := testContext(t)
	fake := startFakeVarnishd(t, false)
	t.Setenv("VARNISH_DEFAULT_N", writeWorkdir(t, map[string]string{"-T": cliAddressLine(fake.addrPort)}))
	conn, err := Connect(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	pingOnce(t, ctx, conn, fake)
}

// A missing working directory, or one left by an instance that no longer runs, does not stop
// the search.
func TestConnectNamesInOrder(t *testing.T) {
	ctx := testContext(t)
	fake := startFakeVarnishd(t, false)
	missing := filepath.Join(t.TempDir(), "missing")
	stale := writeWorkdir(t, map[string]string{"-T": cliAddressLine(netip.MustParseAddrPort(closedAddress(t)))})
	running := writeWorkdir(t, map[string]string{"-T": cliAddressLine(fake.addrPort)})
	conn, err := New().connectNames(ctx, []string{missing, stale, running})
	if err != nil {
		t.Fatal(err)
	}
	pingOnce(t, ctx, conn, fake)
}

func TestConnectNamesReportsEveryFailure(t *testing.T) {
	ctx := testContext(t)
	first := filepath.Join(t.TempDir(), "first")
	second := filepath.Join(t.TempDir(), "second")
	conn, err := New().connectNames(ctx, []string{first, second})
	if err == nil {
		conn.Close()
		t.Fatal("got a connection without any instance")
	}
	if !strings.Contains(err.Error(), first) || !strings.Contains(err.Error(), second) {
		t.Errorf("error %q does not name both %s and %s", err, first, second)
	}
}
