package adm

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"
)

// ConnBuilder configures a connection to varnishd's CLI. Create one with [New], set what is
// known, then call [ConnBuilder.Connect], or [ConnBuilder.Accept] for a varnishd started with -M.
//
//	conn, err := adm.New().SetAddresses("localhost:6082").SetSecret(secret).Connect(ctx)
type ConnBuilder struct {
	name       string
	addresses  []string
	secret     []byte
	secretFile string
}

// New returns a ConnBuilder. With nothing set, Connect reaches the default instance, as
// varnishadm without arguments does.
func New() *ConnBuilder {
	return &ConnBuilder{}
}

// SetName sets the instance, as varnishd's -n argument: a working directory, or a name relative
// to /var/lib/varnish. Connect reads the CLI addresses and the path of the secret file from it,
// unless SetAddresses gives the addresses.
//
// Without a name, Connect finds the default instance as varnishadm does: $VARNISH_DEFAULT_N when
// it is set and not empty, else /var/lib/varnish/varnishd (Varnish Cache), then
// /var/lib/varnish/<host name> (Varnish Enterprise 6.0).
func (b *ConnBuilder) SetName(name string) *ConnBuilder {
	b.name = name
	return b
}

// SetAddresses sets the CLI addresses ("host:port"), as varnishd's -T argument. Connect tries
// them in order and does not read the working directory, so the secret then comes from
// SetSecret or SetSecretFile only. Called with no address, it clears them.
func (b *ConnBuilder) SetAddresses(addresses ...string) *ConnBuilder {
	b.addresses = addresses
	return b
}

// SetSecret sets the content of the secret file, so that no file is opened. It takes precedence
// over SetSecretFile and over the file the working directory names. A nil secret clears it, so a
// file is read again; an empty, non-nil secret is used as it is.
func (b *ConnBuilder) SetSecret(secret []byte) *ConnBuilder {
	b.secret = secret
	return b
}

// SetSecretFile sets the path of the secret file, as varnishd's -S argument. It takes precedence
// over the file the working directory names.
func (b *ConnBuilder) SetSecretFile(path string) *ConnBuilder {
	b.secretFile = path
	return b
}

// Connect opens a connection to the first address that answers, and authenticates if varnishd
// asks for it. The secret is read only then, so none is needed for an instance started with
// -S none; without one, a varnishd that asks for it gives [ErrNoSecret].
func (b *ConnBuilder) Connect(ctx context.Context) (*Conn, error) {
	if len(b.addresses) > 0 {
		return b.connectAddresses(ctx, b.addresses, "")
	}
	if b.name == "" {
		return b.connectNames(ctx, defaultNames())
	}
	return b.connectNames(ctx, []string{b.name})
}

// Accept waits for varnishd to connect to listener, as with its -M argument, and authenticates
// if varnishd asks for it, like [ConnBuilder.Connect]. The name and the addresses are not used.
// ctx cancellation unblocks the Accept call when the listener implements SetDeadline (e.g.
// *net.TCPListener).
func (b *ConnBuilder) Accept(ctx context.Context, listener net.Listener) (*Conn, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	dl, _ := listener.(interface{ SetDeadline(time.Time) error })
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

	connInner, err := listener.Accept()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return start(ctx, connInner, b.secretSource(""))
}

// defaultNames returns the instances to try when no name is given, as varnishadm finds them:
// $VARNISH_DEFAULT_N when it is set and not empty, else "varnishd" (Varnish Cache), then the
// host name (Varnish Enterprise 6.0, which ignores VARNISH_DEFAULT_N).
func defaultNames() []string {
	if name := os.Getenv("VARNISH_DEFAULT_N"); name != "" {
		return []string{name}
	}
	names := []string{"varnishd"}
	if hostname, err := os.Hostname(); err == nil && hostname != "" && hostname != "varnishd" {
		names = append(names, hostname)
	}
	return names
}

// connectNames connects to the first of the instances that answers, and returns the errors of
// all of them when none does.
func (b *ConnBuilder) connectNames(ctx context.Context, names []string) (*Conn, error) {
	var errs []error
	for _, name := range names {
		conn, err := b.connectInstance(ctx, name)
		if err == nil {
			return conn, nil
		}
		errs = append(errs, err)
	}
	if len(errs) == 1 {
		return nil, errs[0]
	}
	return nil, errors.Join(errs...)
}

// connectInstance reads the CLI addresses and the path of the secret file from the working
// directory of the instance, and connects to it.
func (b *ConnBuilder) connectInstance(ctx context.Context, name string) (*Conn, error) {
	addrPorts, secretPath, err := findEndpointData(name)
	if err != nil {
		return nil, err
	}
	if len(addrPorts) == 0 {
		return nil, fmt.Errorf("no available endpoint for %s", name)
	}
	addresses := make([]string, 0, len(addrPorts))
	for _, addrPort := range addrPorts {
		addresses = append(addresses, addrPort.String())
	}
	return b.connectAddresses(ctx, addresses, secretPath)
}

// connectAddresses connects to the first of the addresses that answers, and returns the last
// error when none does.
func (b *ConnBuilder) connectAddresses(ctx context.Context, addresses []string, discoveredFile string) (*Conn, error) {
	secret := b.secretSource(discoveredFile)
	var lastErr error
	for _, address := range addresses {
		connInner, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
		if err != nil {
			lastErr = err
			continue
		}
		conn, err := start(ctx, connInner, secret)
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// secretSource returns what gives the secret when varnishd asks for it: the content given to
// SetSecret, else the content of the file given to SetSecretFile, else the content of
// discoveredFile, the file the working directory names.
func (b *ConnBuilder) secretSource(discoveredFile string) func() ([]byte, error) {
	secret, secretFile := b.secret, b.secretFile
	if secretFile == "" {
		secretFile = discoveredFile
	}
	return func() ([]byte, error) {
		switch {
		case secret != nil:
			return secret, nil
		case secretFile != "":
			return os.ReadFile(secretFile)
		default:
			return nil, ErrNoSecret
		}
	}
}

// start authenticates on a new connection, and closes it on error.
func start(ctx context.Context, connInner net.Conn, secret func() ([]byte, error)) (*Conn, error) {
	conn := &Conn{Conn: connInner}
	if err := conn.authenticate(ctx, secret); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}
