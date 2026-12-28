package adm

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The challenge and the secret of fakeVarnishd, and the answer varnishd expects for them:
// printf 'abcdefghijklmnopqrstuvwxyzabcdef\nsecret\nabcdefghijklmnopqrstuvwxyzabcdef\n' | sha256sum
const (
	fakeChallenge = "abcdefghijklmnopqrstuvwxyzabcdef"
	fakeSecret    = "secret\n"
	fakeAnswer    = "4612dbda0cbd8dcf32665ded74ada5fb344bbaea6f2e41ad9a99688eab0784f4"
)

type fakeVarnishd struct {
	addrPort netip.AddrPort
	lines    chan string
}

// startFakeVarnishd answers on the loopback interface like varnishd's CLI. With authenticate, it
// sends a challenge and accepts fakeAnswer only; without, it sends the banner at once, as
// varnishd -S none does. It answers ping with PONG and anything else with an empty 200, and
// records every line it receives.
func startFakeVarnishd(t *testing.T, authenticate bool) *fakeVarnishd {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	fake := &fakeVarnishd{
		addrPort: netip.MustParseAddrPort(listener.Addr().String()),
		lines:    make(chan string, 64),
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go fake.serve(conn, authenticate)
		}
	}()
	return fake
}

func (f *fakeVarnishd) serve(conn net.Conn, authenticate bool) {
	defer conn.Close()
	f.converse(conn, authenticate)
}

// converse plays varnishd's side of a connection, whichever end opened it.
func (f *fakeVarnishd) converse(conn net.Conn, authenticate bool) {
	reader := bufio.NewReader(conn)
	if authenticate {
		writeTestMessage(conn, 107, fakeChallenge+"\n\nAuthentication required.\n")
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		f.lines <- line
		if line != "auth "+fakeAnswer+"\n" {
			writeTestMessage(conn, 500, "Authentication failure.")
			return
		}
	}
	writeTestMessage(conn, 200, "-----------------------------\nVarnish Cache CLI 1.0\n-----------------------------\n")
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		f.lines <- line
		if strings.HasPrefix(line, "ping") {
			writeTestMessage(conn, 200, "PONG 1798422417 1.0")
		} else {
			writeTestMessage(conn, 200, "")
		}
	}
}

// received returns the lines received so far.
func (f *fakeVarnishd) received() []string {
	var lines []string
	for {
		select {
		case line := <-f.lines:
			lines = append(lines, line)
		default:
			return lines
		}
	}
}

func writeTestMessage(w io.Writer, status int, body string) {
	fmt.Fprintf(w, "%-3d %-8d\n%s\n", status, len(body), body)
}

// writeWorkdir creates a working directory whose _.vsm_mgt/_.index lists an Arg segment for each
// of "-T" and "-S" present in args, in the shape varnishd gives them.
func writeWorkdir(t *testing.T, args map[string]string) string {
	t.Helper()
	workdir := t.TempDir()
	directory := filepath.Join(workdir, "_.vsm_mgt")
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	index := "# 1 1798422417\n+ _.Stat.9682495698f9b33d 0 80 Stat MGT\n"
	for number, ident := range []string{"-T", "-S"} {
		content, ok := args[ident]
		if !ok {
			continue
		}
		segment := fmt.Sprintf("_.Arg.%016x", number+1)
		padded := content + strings.Repeat("\x00", 40)
		if err := os.WriteFile(filepath.Join(directory, segment), []byte(padded), 0o644); err != nil {
			t.Fatal(err)
		}
		index += fmt.Sprintf("+ %s 0 %d Arg %s\n", segment, len(padded), ident)
	}
	index += "+ _.Params.ec596a886c203693 0 800 Params \n"
	if err := os.WriteFile(filepath.Join(directory, "_.index"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	return workdir
}

func writeSecretFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(fakeSecret), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// pingOnce checks that conn works, and that the fake received no line other than the ones
// expected before the ping.
func pingOnce(t *testing.T, ctx context.Context, conn *Conn, fake *fakeVarnishd, before ...string) {
	t.Helper()
	defer conn.Close()
	if err := conn.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%q", append(before, "ping\n"))
	if got := fmt.Sprintf("%q", fake.received()); got != want {
		t.Errorf("varnishd received %s, want %s", got, want)
	}
}

func TestConnectRawWithSecretFile(t *testing.T) {
	ctx := testContext(t)
	fake := startFakeVarnishd(t, true)
	conn, err := ConnectRaw(ctx, fake.addrPort, writeSecretFile(t))
	if err != nil {
		t.Fatal(err)
	}
	pingOnce(t, ctx, conn, fake, "auth "+fakeAnswer+"\n")
}

func TestConnectRawWithWrongSecret(t *testing.T) {
	ctx := testContext(t)
	fake := startFakeVarnishd(t, true)
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte("wrong\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	conn, err := ConnectRaw(ctx, fake.addrPort, path)
	if err == nil {
		conn.Close()
		t.Fatal("got a connection with the wrong secret")
	}
}

// varnishd -S none sends its banner with status 200 instead of a challenge.
func TestConnectRawWithoutAuthentication(t *testing.T) {
	ctx := testContext(t)
	fake := startFakeVarnishd(t, false)
	conn, err := ConnectRaw(ctx, fake.addrPort, "")
	if err != nil {
		t.Fatal(err)
	}
	pingOnce(t, ctx, conn, fake)
}

func TestConnectRawWithoutSecretWhenRequired(t *testing.T) {
	ctx := testContext(t)
	fake := startFakeVarnishd(t, true)
	conn, err := ConnectRaw(ctx, fake.addrPort, "")
	if !errors.Is(err, ErrNoSecret) {
		if err == nil {
			conn.Close()
		}
		t.Fatalf("got %v, want ErrNoSecret", err)
	}
}

// The working directory of an instance started with -S none has no -S segment.
func TestConnectWorkdirWithoutSecret(t *testing.T) {
	ctx := testContext(t)
	fake := startFakeVarnishd(t, false)
	workdir := writeWorkdir(t, map[string]string{"-T": fake.addrPort.Addr().String() + " " + fmt.Sprint(fake.addrPort.Port()) + "\n"})
	conn, err := Connect(ctx, workdir)
	if err != nil {
		t.Fatal(err)
	}
	pingOnce(t, ctx, conn, fake)
}

func TestConnectWorkdirWithSecret(t *testing.T) {
	ctx := testContext(t)
	fake := startFakeVarnishd(t, true)
	workdir := writeWorkdir(t, map[string]string{
		"-T": "::1 1\n" + fake.addrPort.Addr().String() + " " + fmt.Sprint(fake.addrPort.Port()) + "\n",
		"-S": writeSecretFile(t),
	})
	conn, err := Connect(ctx, workdir)
	if err != nil {
		t.Fatal(err)
	}
	pingOnce(t, ctx, conn, fake, "auth "+fakeAnswer+"\n")
}

// With -M, varnishd connects to the program and starts the conversation the same way.
func TestAcceptWithoutAuthentication(t *testing.T) {
	ctx := testContext(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	fake := &fakeVarnishd{lines: make(chan string, 64)}
	go func() {
		conn, err := net.Dial("tcp", listener.Addr().String())
		if err != nil {
			return
		}
		defer conn.Close()
		fake.converse(conn, false)
	}()
	conn, err := Accept(ctx, listener, "")
	if err != nil {
		t.Fatal(err)
	}
	pingOnce(t, ctx, conn, fake)
}

// closedAddress returns a loopback address on which nothing listens.
func closedAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	return address
}

// SetSecret gives the content of the secret: no file is opened, even when one is named.
func TestBuilderSecretOpensNoFile(t *testing.T) {
	ctx := testContext(t)
	fake := startFakeVarnishd(t, true)
	conn, err := New().
		SetAddresses(fake.addrPort.String()).
		SetSecretFile("/nonexistent/secret").
		SetSecret([]byte(fakeSecret)).
		Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pingOnce(t, ctx, conn, fake, "auth "+fakeAnswer+"\n")
}

func TestBuilderTriesAddressesInOrder(t *testing.T) {
	ctx := testContext(t)
	fake := startFakeVarnishd(t, false)
	conn, err := New().SetAddresses(closedAddress(t), fake.addrPort.String()).Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pingOnce(t, ctx, conn, fake)
}

// With addresses given, the working directory is not read.
func TestBuilderAddressesSkipWorkdir(t *testing.T) {
	ctx := testContext(t)
	fake := startFakeVarnishd(t, false)
	conn, err := New().SetName("/nonexistent/workdir").SetAddresses(fake.addrPort.String()).Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pingOnce(t, ctx, conn, fake)
}

// The address comes from the working directory, the secret from SetSecret rather than from the
// file the working directory names.
func TestBuilderSecretOverridesWorkdir(t *testing.T) {
	ctx := testContext(t)
	fake := startFakeVarnishd(t, true)
	workdir := writeWorkdir(t, map[string]string{
		"-T": fake.addrPort.Addr().String() + " " + fmt.Sprint(fake.addrPort.Port()) + "\n",
		"-S": "/nonexistent/secret",
	})
	conn, err := New().SetName(workdir).SetSecret([]byte(fakeSecret)).Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pingOnce(t, ctx, conn, fake, "auth "+fakeAnswer+"\n")
}

func TestBuilderAccept(t *testing.T) {
	ctx := testContext(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	fake := &fakeVarnishd{lines: make(chan string, 64)}
	go func() {
		conn, err := net.Dial("tcp", listener.Addr().String())
		if err != nil {
			return
		}
		defer conn.Close()
		fake.converse(conn, true)
	}()
	conn, err := New().SetSecret([]byte(fakeSecret)).Accept(ctx, listener)
	if err != nil {
		t.Fatal(err)
	}
	pingOnce(t, ctx, conn, fake, "auth "+fakeAnswer+"\n")
}
