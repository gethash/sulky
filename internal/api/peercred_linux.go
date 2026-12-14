package api

import "golang.org/x/sys/unix"

// peerUID is the user id of the process at the other end of a unix socket.
func peerUID(fd uintptr) (uint32, error) {
	u, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return 0, err
	}
	return u.Uid, nil
}
