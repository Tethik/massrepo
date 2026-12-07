package workspace

import (
	"bytes"
	"io"
	"strings"
)

// maxOSCLen bounds how much of an OSC sequence titleWriter buffers. Anything
// longer is flushed verbatim so a stray or malicious sequence cannot stall output.
const maxOSCLen = 4096

// sessionTitle is the terminal title prefix identifying a session.
func sessionTitle(workspaceName, sessionID string) string {
	return "[" + workspaceName + "] " + sessionID
}

// titleState is the position of titleWriter's escape-sequence parser.
type titleState int

const (
	stateGround titleState = iota // plain output
	stateEsc                      // saw ESC in plain output
	stateOSC                      // inside ESC ] ... collecting the payload
	stateOSCEsc                   // saw ESC inside an OSC (maybe the ST terminator)
)

// titleWriter forwards terminal output to w, rewriting every window-title
// escape sequence (OSC 0 and OSC 2) so the title starts with prefix:
// "<prefix> : <title>". All other bytes, including other OSC sequences, pass
// through unchanged. It handles sequences split across Write calls.
type titleWriter struct {
	w      io.Writer
	prefix string
	state  titleState
	osc    []byte // OSC payload collected so far (after "ESC ]")
}

func newTitleWriter(w io.Writer, prefix string) *titleWriter {
	return &titleWriter{w: w, prefix: prefix}
}

// Write implements io.Writer.
func (t *titleWriter) Write(p []byte) (int, error) {
	var out bytes.Buffer
	out.Grow(len(p))
	for i := 0; i < len(p); i++ {
		t.step(&out, p[i])
	}
	if _, err := t.w.Write(out.Bytes()); err != nil {
		return 0, err
	}
	return len(p), nil
}

// step advances the parser by one byte, appending any output to out.
func (t *titleWriter) step(out *bytes.Buffer, b byte) {
	switch t.state {
	case stateGround:
		if b == 0x1b {
			t.state = stateEsc
			return
		}
		out.WriteByte(b)
	case stateEsc:
		switch b {
		case ']':
			t.state = stateOSC
			t.osc = t.osc[:0]
		case 0x1b:
			out.WriteByte(0x1b) // emit the first ESC, stay pending on the second
		default:
			out.WriteByte(0x1b)
			out.WriteByte(b)
			t.state = stateGround
		}
	case stateOSC:
		switch b {
		case 0x07:
			t.finishOSC(out, "\a")
		case 0x1b:
			t.state = stateOSCEsc
		default:
			t.osc = append(t.osc, b)
			if len(t.osc) > maxOSCLen {
				t.abortOSC(out)
			}
		}
	case stateOSCEsc:
		if b == '\\' {
			t.finishOSC(out, "\x1b\\")
			return
		}
		// Not a terminator: flush the incomplete OSC and reparse from the ESC.
		t.abortOSC(out)
		t.state = stateEsc
		t.step(out, b)
	}
}

// finishOSC emits a complete OSC sequence, rewriting it if it sets the title.
func (t *titleWriter) finishOSC(out *bytes.Buffer, terminator string) {
	t.state = stateGround
	payload := string(t.osc)
	ps, text, ok := strings.Cut(payload, ";")
	if ok && (ps == "0" || ps == "2") {
		payload = ps + ";" + t.prefixed(text)
	}
	out.WriteString("\x1b]")
	out.WriteString(payload)
	out.WriteString(terminator)
}

// abortOSC flushes a partially collected OSC sequence verbatim.
func (t *titleWriter) abortOSC(out *bytes.Buffer) {
	t.state = stateGround
	out.WriteString("\x1b]")
	out.Write(t.osc)
}

// prefixed returns title with the session prefix prepended.
func (t *titleWriter) prefixed(title string) string {
	switch {
	case title == "":
		return t.prefix
	case strings.HasPrefix(title, t.prefix):
		return title
	default:
		return t.prefix + " : " + title
	}
}
