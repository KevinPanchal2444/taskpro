package app

import "syscall"

// space says how many bytes the server can still write into a folder, and how large its disk is. The error says why it
// cannot write there. Nothing is written.
func space(folder string) (free, size uint64, err error) {
	const write = 2
	if err := syscall.Access(folder, write); err != nil {
		return 0, 0, err
	}
	var disk syscall.Statfs_t
	if err := syscall.Statfs(folder, &disk); err != nil {
		return 0, 0, err
	}
	block := uint64(disk.Bsize) // #nosec G115 -- the size of a block is never negative
	return disk.Bavail * block, disk.Blocks * block, nil
}
