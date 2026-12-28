package adm

import "fmt"

// Status codes of the CLI protocol, as varnishd defines them (enum VCLI_status_e in vcli.h).
const (
	StatusSyntax           = 100 // CLIS_SYNTAX: the command line could not be parsed
	StatusUnknown          = 101 // CLIS_UNKNOWN: unknown command
	StatusUnimplemented    = 102 // CLIS_UNIMPL: known but not implemented, such as an unsupported -j
	StatusTooFewArguments  = 104 // CLIS_TOOFEW
	StatusTooManyArguments = 105 // CLIS_TOOMANY
	StatusParameter        = 106 // CLIS_PARAM: an argument was refused
	StatusAuthentication   = 107 // CLIS_AUTH: authentication required
	StatusOK               = 200 // CLIS_OK
	StatusTruncated        = 201 // CLIS_TRUNCATED: the answer was cut at the cli_limit parameter
	StatusCannot           = 300 // CLIS_CANT: the command cannot be done now, such as panic.show without a panic
	StatusCommunication    = 400 // CLIS_COMMS
	StatusClose            = 500 // CLIS_CLOSE: varnishd closes the connection, as after quit
)

// StatusError is the error of a command that varnishd answered with a status other than
// StatusOK. [Conn.Ask] and the typed methods return it; get it with errors.As.
type StatusError struct {
	Command string // the command as sent, without its final newline
	Status  int    // the status of the answer, such as StatusUnknown or StatusTruncated
	Message string // the body of the answer
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("command: %s\nfailed with %d status and message:\n%s", e.Command, e.Status, e.Message)
}
