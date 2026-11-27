package gateways

import "errors"

type channelCreationFailure struct {
	err      error
	rejected bool
}

func (e *channelCreationFailure) Error() string { return e.err.Error() }
func (e *channelCreationFailure) Unwrap() error { return e.err }

func rejectedChannelCreation(err error) error {
	return &channelCreationFailure{err: err, rejected: true}
}

// ChannelCreationRejected 区分明确拒绝、尚未派发与未知上游结果。
func ChannelCreationRejected(err error) bool {
	var failure *channelCreationFailure
	return errors.As(err, &failure) && failure.rejected
}
