package api

import "golang.org/x/sys/unix"

// peerUID is the user id of the process at the other end of a unix socket.
func peerUID(fd uintptr) (uint32, error) {
	x, err := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	if err != nil {
		return 0, err
	}
	return x.Uid, nil
}
