//go:build windows

package chat

import (
	"os"

	"golang.org/x/sys/windows"
)

// enterCbreak 关闭行输入与回显、保留 Ctrl+C 处理，回复期间逐键读到 Esc
func enterCbreak(file *os.File) (func(), error) {
	handle := windows.Handle(file.Fd())
	var saved uint32
	if err := windows.GetConsoleMode(handle, &saved); err != nil {
		return nil, err
	}
	next := saved &^ (windows.ENABLE_LINE_INPUT | windows.ENABLE_ECHO_INPUT)
	if err := windows.SetConsoleMode(handle, next); err != nil {
		return nil, err
	}
	return func() { _ = windows.SetConsoleMode(handle, saved) }, nil
}
