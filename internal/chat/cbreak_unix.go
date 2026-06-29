//go:build darwin || linux || freebsd

package chat

import (
	"os"

	"golang.org/x/sys/unix"
)

// enterCbreak 关闭行缓冲与回显、保留信号与输出换行处理：
// 回复期间要逐键读到 Esc，Ctrl+C 仍走 SIGINT，模型输出的换行照常回到行首
func enterCbreak(file *os.File) (func(), error) {
	fd := int(file.Fd())
	saved, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	if err != nil {
		return nil, err
	}
	next := *saved
	next.Lflag &^= unix.ICANON | unix.ECHO
	next.Cc[unix.VMIN] = 1
	next.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, ioctlSetTermios, &next); err != nil {
		return nil, err
	}
	return func() { _ = unix.IoctlSetTermios(fd, ioctlSetTermios, saved) }, nil
}
