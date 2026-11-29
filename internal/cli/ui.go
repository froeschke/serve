package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type UI struct {
	Out   io.Writer
	Err   io.Writer
	JSON  bool
	Quiet bool
}

func (u *UI) Step(format string, args ...any) {
	if u.Quiet {
		return
	}
	fmt.Fprintf(u.Err, "→ "+format+"\n", args...)
}

func (u *UI) Info(format string, args ...any) {
	if u.Quiet {
		return
	}
	fmt.Fprintf(u.Err, "  "+format+"\n", args...)
}

func (u *UI) Warn(format string, args ...any) {
	fmt.Fprintf(u.Err, "warning: "+format+"\n", args...)
}

func (u *UI) Success(format string, args ...any) {
	if u.Quiet {
		return
	}
	fmt.Fprintf(u.Out, "✓ "+format+"\n", args...)
}

func (u *UI) Printf(format string, args ...any) {
	fmt.Fprintf(u.Out, format, args...)
}

func (u *UI) JSONEnabled() bool { return u.JSON }

func (u *UI) EmitJSON(value any) error {
	enc := json.NewEncoder(u.Out)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(value)
}

func indent(lines []string) string {
	return strings.Join(lines, "\n  ")
}
