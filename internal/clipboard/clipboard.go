// Package clipboard copies text to the system clipboard, the Go counterpart
// of FluenTUI.Clipboard in lib/fluentui/clipboard.ex. It wraps
// golang.design/x/clipboard so the TUI can inject the writer as its
// ClipboardWriter and report a failed copy on the status line instead of
// crashing, the way FluenTUI's Clipboard.copy returns
// {:error, {:clipboard_tool_not_found}} when no clipboard tool is found.
package clipboard

import (
	"context"

	goclip "golang.design/x/clipboard"
)

// Writer copies text to the system clipboard. It satisfies the TUI's
// ClipboardWriter interface: Write places the bytes on the clipboard and
// returns any failure so the caller can flash it.
type Writer struct {
	// write is the underlying clipboard write. New injects the system
	// backend; tests inject a recorder or a failing one.
	write func([]byte) error
}

// newWriter builds a Writer around the given clipboard write function.
func newWriter(write func([]byte) error) *Writer {
	return &Writer{write: write}
}

// New builds the clipboard writer TranslaTTY injects into the TUI, backed by
// golang.design/x/clipboard. The system clipboard is initialised once; when
// none is available — a Linux server without a display, say — every Write
// reports the init error instead of the copy crashing the app, mirroring
// FluenTUI's Clipboard.copy degrading to an error tuple when no clipboard
// candidate runs.
func New() *Writer {
	if err := goclip.Init(); err != nil {
		return newWriter(func([]byte) error { return err })
	}
	return newWriter(writeSystemClipboard)
}

// writeSystemClipboard puts b on the system clipboard as plain text. The
// "replaced later" channel Write returns is dropped: the copy is done as
// soon as Write returns, and a failed write is reported to the caller.
func writeSystemClipboard(b []byte) error {
	_, err := goclip.Write(context.Background(), goclip.FmtText, b)
	return err
}

// Write places b on the clipboard. A failed copy is returned to the caller,
// which reports it on the status line; the app keeps running either way.
func (w *Writer) Write(b []byte) error {
	return w.write(b)
}
