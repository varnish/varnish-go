// Communicate with a running Varnish instance, the same way the varnishadm command does.
package adm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// An open connection to varnishd's admin socket.
type Conn struct {
	net.Conn
	versionMutex  sync.Mutex
	cachedVersion *BannerVersion
}

const workdirBase = "/var/lib/varnish"

// ErrNoSecret is returned when varnishd asks for authentication and no secret was given.
var ErrNoSecret = errors.New("adm: varnishd asks for authentication and no secret was given")

// withContext runs fn under ctx. It forwards the deadline to the connection and
// spawns a goroutine that expires the connection immediately if the context is
// cancelled mid-I/O. The goroutine is guaranteed to exit before withContext returns.
func (c *Conn) withContext(ctx context.Context, fn func() error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	deadline, _ := ctx.Deadline() // zero clears deadline
	c.SetDeadline(deadline)

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case <-ctx.Done():
			select {
			case <-done: // fn already finished; don't clobber deadline
			default:
				c.SetDeadline(time.Unix(1, 0)) // epoch+1s — always past, unblocks I/O immediately
			}
		case <-done:
		}
	}()
	defer func() {
		close(done)
		wg.Wait()
		if ctx.Err() == nil {
			c.SetDeadline(time.Time{}) // restore no-deadline only when context is still valid
		}
	}()

	err := fn()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func findEndpointData(name string) (addrPorts []netip.AddrPort, secretPath string, err error) {
	if name == "" {
		name = "varnishd"
	}
	if name[0] != '/' {
		name = filepath.Join(workdirBase, name)
	}

	p := filepath.Join(name, "_.vsm_mgt", "_.index")
	buf, err := os.ReadFile(p)
	if err != nil {
		return
	}
	// trailing null bytes...
	buf = bytes.Trim(buf, "\x00")

	var SArg string
	var TArg string
	for line := range strings.Lines(string(buf)) {
		fields := strings.Fields(line)
		if len(fields) < 6 ||
			fields[0] != "+" ||
			fields[4] != "Arg" {
			continue
		}
		if fields[5] == "-T" {
			TArg = fields[1]
		} else if fields[5] == "-S" {
			SArg = fields[1]
		}
	}

	// An instance started with -S none has no -S segment, and needs no secret.
	if SArg != "" {
		p = filepath.Join(name, "_.vsm_mgt", SArg)
		buf, err = os.ReadFile(p)
		if err != nil {
			return
		}
		buf = bytes.Trim(buf, "\x00")
		secretPath = string(buf)
	}

	if TArg == "" {
		err = fmt.Errorf("adm: %s lists no CLI address (-T)", filepath.Join(name, "_.vsm_mgt", "_.index"))
		return
	}
	p = filepath.Join(name, "_.vsm_mgt", TArg)
	buf, err = os.ReadFile(p)
	if err != nil {
		return
	}
	buf = bytes.Trim(buf, "\x00")

	for line := range strings.Lines(string(buf)) {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		var addr netip.Addr
		var port uint64
		addr, err = netip.ParseAddr(fields[0])
		if err != nil {
			return
		}

		port, err = strconv.ParseUint(fields[1], 10, 16)
		if err != nil {
			return
		}
		addrPorts = append(addrPorts, netip.AddrPortFrom(addr, uint16(port)))
	}

	return
}

// authenticate reads the first message of a new connection and answers its challenge, if any.
// The secret file is read only when varnishd asks for it. The caller closes the connection on
// error.
func (c *Conn) authenticate(ctx context.Context, secretPath string) error {
	status, challenge, err := c.ReadMessage(ctx)
	if err != nil {
		return err
	}
	switch status {
	case StatusOK:
		// varnishd -S none: the first message is the banner, and there is nothing to answer.
		return nil
	case StatusAuthentication:
	default:
		return fmt.Errorf("adm: unexpected status %d when connecting: %s", status, bytes.TrimSpace(challenge))
	}
	if len(challenge) < 32 {
		return fmt.Errorf("adm: authentication challenge too short")
	}
	if secretPath == "" {
		return ErrNoSecret
	}
	secret, err := os.ReadFile(secretPath)
	if err != nil {
		return err
	}
	hasher := sha256.New()
	hasher.Write(challenge[:32])
	hasher.Write([]byte("\n"))
	hasher.Write(secret)
	hasher.Write(challenge[:32])
	hasher.Write([]byte("\n"))

	// Not through Ask: its error would carry the answer to the challenge.
	status, message, err := c.exchange(ctx, "auth "+hex.EncodeToString(hasher.Sum(nil))+"\n")
	if err != nil {
		return err
	}
	if status != StatusOK {
		return fmt.Errorf("adm: authentication refused with status %d: %s", status, bytes.TrimSpace(message))
	}
	return nil
}

// Connect opens a [Conn] using the name of the target Varnish (varnishd's "-n" argument).
func Connect(ctx context.Context, name string) (*Conn, error) {
	addrPorts, secretPath, err := findEndpointData(name)
	if err != nil {
		return nil, err
	}

	if len(addrPorts) == 0 {
		return nil, fmt.Errorf("no available endpoint for %s", name)
	}

	var lastErr error
	for _, addrPort := range addrPorts {
		conn, err := ConnectRaw(ctx, addrPort, secretPath)
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// ConnectRaw is the same as [Connect], but you need to provide the endpoint and path to the secret file.
// Those correspond to the "-T" and "-S" varnishd arguments respectively.
func ConnectRaw(ctx context.Context, addrPort netip.AddrPort, secretPath string) (*Conn, error) {
	connInner, err := (&net.Dialer{}).DialContext(ctx, "tcp", addrPort.String())
	if err != nil {
		return nil, err
	}
	conn := &Conn{Conn: connInner}
	if err = conn.authenticate(ctx, secretPath); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// Accept is the same as [ConnectRaw] but expects a [net.Listener] that corresponds to the varnishd's "-m" argument.
// ctx cancellation unblocks the Accept call when the listener implements SetDeadline (e.g. *net.TCPListener).
func Accept(ctx context.Context, sock net.Listener, secretPath string) (*Conn, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	dl, _ := sock.(interface{ SetDeadline(time.Time) error })
	var setDeadline bool // true if we ever called dl.SetDeadline; safe to read after wg.Wait()
	if dl != nil {
		if deadline, ok := ctx.Deadline(); ok {
			dl.SetDeadline(deadline)
			setDeadline = true
		}
	}

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case <-ctx.Done():
			select {
			case <-done: // Accept already returned; don't clobber deadline
			default:
				if dl != nil {
					dl.SetDeadline(time.Unix(1, 0)) // epoch+1s — always past, unblocks I/O immediately
					setDeadline = true
				}
			}
		case <-done:
		}
	}()
	defer func() {
		close(done)
		wg.Wait()
		if dl != nil && setDeadline {
			dl.SetDeadline(time.Time{}) // clear deadline; listener may be reused
		}
	}()

	connInner, err := sock.Accept()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	conn := &Conn{Conn: connInner}
	if err = conn.authenticate(ctx, secretPath); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// headerLength is the length of the first line of every message: a three-digit status, a space,
// the length of the body left-aligned in eight characters, and a newline ("%-3d %-8zd\n" in
// varnishd, CLI_LINE0_LEN in vcli.h).
const headerLength = 13

// readMessage reads one admin protocol message from reader, without context handling. Callers
// are responsible for setting deadlines before calling. The returned message is the body
// followed by its newline.
//
// The header is checked against the format varnishd writes, so the body is at most 99,999,999
// bytes, the maximum of the cli_limit parameter. The body is read as it arrives rather than
// allocated from the length the peer announces.
func readMessage(reader io.Reader) (status int, message []byte, err error) {
	var header [headerLength]byte
	if _, err = io.ReadFull(reader, header[:]); err != nil {
		return 0, nil, err
	}
	status, length, err := parseHeader(header[:])
	if err != nil {
		return 0, nil, err
	}
	message, err = io.ReadAll(io.LimitReader(reader, int64(length)+1))
	if err != nil {
		return 0, nil, err
	}
	if len(message) <= length {
		return 0, nil, io.ErrUnexpectedEOF
	}
	if message[length] != '\n' {
		return 0, nil, fmt.Errorf("adm: message body of %d bytes not followed by a newline", length)
	}
	return status, message, nil
}

// parseHeader returns the status and the body length announced by a message header, or an
// error when the header does not have the shape varnishd gives it.
func parseHeader(header []byte) (status int, length int, err error) {
	statusField := header[0:3]
	lengthField := bytes.TrimRight(header[4:12], " ")
	if header[3] != ' ' || header[12] != '\n' || len(lengthField) == 0 ||
		!onlyDigits(statusField) || !onlyDigits(lengthField) || statusField[0] == '0' {
		return 0, 0, fmt.Errorf("adm: malformed message header %q", header)
	}
	status, _ = strconv.Atoi(string(statusField))
	length, _ = strconv.Atoi(string(lengthField))
	return status, length, nil
}

func onlyDigits(field []byte) bool {
	for _, character := range field {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

// ReadMessage reads the next message from the admin socket.
// Note that you probably only need this if you opened a raw connection to the socket,
// possibly to read the authentication nonce.
func (c *Conn) ReadMessage(ctx context.Context) (status int, message []byte, err error) {
	err = c.withContext(ctx, func() error {
		var e error
		status, message, e = readMessage(c)
		return e
	})
	return
}

// Ask sends a request to the admin socket. It joins all the provided strings with spaces and adds a newline
// before pushing the buffer on the wire. This will error if the status code of the response isn't 200.
//
// An argument may not hold a newline, a carriage return or a NUL byte: varnishd ends a command at
// the first two and ignores what follows the third, so such an argument is refused before
// anything is sent. Use [Conn.VCLInline] to send VCL source.
func (c *Conn) Ask(ctx context.Context, args ...string) (message string, err error) {
	status, buf, err := c.AskRaw(ctx, args...)
	message = string(buf)
	if err == nil && status != StatusOK {
		err = &StatusError{Command: strings.Join(args, " "), Status: status, Message: message}
	}
	return
}

// AskRaw is a lower-level version of [Conn.Ask] giving access to the status code and to the message as [[]byte].
// Its arguments are checked like those of [Conn.Ask].
func (c *Conn) AskRaw(ctx context.Context, args ...string) (status int, message []byte, err error) {
	if err = checkArguments(args); err != nil {
		return 0, nil, err
	}
	return c.exchange(ctx, strings.Join(args, " ")+"\n")
}

// exchange sends one command, which may span lines, and reads the answer.
func (c *Conn) exchange(ctx context.Context, command string) (status int, message []byte, err error) {
	err = c.withContext(ctx, func() error {
		if _, e := io.WriteString(c, command); e != nil {
			return e
		}
		var e error
		status, message, e = readMessage(c)
		return e
	})
	return
}

// checkArguments refuses an argument that holds a newline, a carriage return or a NUL byte.
func checkArguments(args []string) error {
	for position, argument := range args {
		if strings.ContainsAny(argument, "\n\r\x00") {
			return fmt.Errorf("adm: argument %d holds a newline, a carriage return or a NUL byte", position+1)
		}
	}
	return nil
}
