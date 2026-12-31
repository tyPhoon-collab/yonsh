package display

import (
	"bytes"
	"fmt"
	"io"
)

const Budget = 4 << 10

// Keep only a possible full response, even for an unbounded single line.
type Buffer struct {
	body  bytes.Buffer
	raw   int64
	state byte
	cr    bool
}

func (d *Buffer) Write(p []byte) (int, error) {
	d.raw += int64(len(p))
	for _, c := range p {
		if d.body.Len() > Budget {
			break
		}
		switch d.state {
		case 'e':
			switch c {
			case '[':
				d.state = 'c'
			case ']', 'P', 'X', '^', '_':
				d.state = 's'
			default:
				if c < 0x20 || c > 0x2f {
					d.state = 0
				}
			}
			continue
		case 'c':
			if c >= 0x40 && c <= 0x7e {
				d.state = 0
			}
			continue
		case 's':
			if c == 7 {
				d.state = 0
			} else if c == 27 {
				d.state = 't'
			}
			continue
		case 't':
			if c == '\\' {
				d.state = 0
			} else {
				d.state = 's'
			}
			continue
		}
		if c == 27 {
			d.state = 'e'
			continue
		}
		if d.cr && c == '\n' {
			d.cr = false
			continue
		}
		d.cr = c == '\r'
		if d.cr {
			c = '\n'
		}
		d.body.WriteByte(c)
	}
	return len(p), nil
}

func Incomplete(reason string) string {
	if reason == "" {
		return ""
	}
	return " [incomplete: " + reason + "]"
}

func (d *Buffer) Show(w io.Writer, status, reference string, quiet, list bool) {
	if status != "" {
		status += "\n"
	}
	overBudget := len(status)+d.body.Len() > Budget
	if (quiet && d.raw > 0) || overBudget {
		if list {
			fmt.Fprintln(w, "History too large; use @ | head")
			return
		}
		ref := "not saved"
		if reference != "" {
			ref = "@ " + reference
			if overBudget {
				fmt.Fprintf(w, "%s%d bytes omitted. Filter with head, tail, grep, etc.\n%s | head\n", status, d.raw, ref)
				return
			}
		}
		fmt.Fprintf(w, "%s%d bytes omitted (%s)\n", status, d.raw, ref)
		return
	}
	io.WriteString(w, status)
	w.Write(d.body.Bytes())
}
