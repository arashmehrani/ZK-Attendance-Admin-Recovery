package zk

import "errors"

// Typed errors. Every error returned by this package wraps one of these, so the
// UI can explain what happened instead of printing a Go error string.
var (
	ErrDial          = errors.New("device unreachable")
	ErrPort          = errors.New("serial port could not be opened")
	ErrUnauthorized  = errors.New("comm key rejected")
	ErrProtocol      = errors.New("malformed or unexpected reply")
	ErrCommandFailed = errors.New("device rejected the command")
	ErrVerifyFailed  = errors.New("write acknowledged but change not present on re-read")
	// ErrDeviceSilent: the handshake succeeded but the device returns ACK_OK
	// with no data for every query. Nothing can be read or verified through it.
	ErrDeviceSilent = errors.New("device accepts the connection but returns no data")
)
