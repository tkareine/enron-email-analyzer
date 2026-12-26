package analyze

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/tkareine/enron-email-analyzer/internal/fixture"
)

func TestReadSender(t *testing.T) {
	const kayMann = "kay.mann@enron.com"
	longestSender := strings.Repeat("x", maxFromHeaderBytes-len("From:"))

	tests := []struct {
		name    string
		message string
		want    string
	}{
		// Common messages
		{"From is among other headers", string(fixture.Mail("kay.mann@enron.com", "plain")), kayMann},
		{"From is the first header", "From: kay.mann@enron.com\r\nSubject: hi\r\n\r\nBody.\r\n", kayMann},
		{"From has display name", string(fixture.Mail("Kay Mann <kay.mann@enron.com>", "display name")), kayMann},
		{"From has quoted display name", string(fixture.Mail(`"Mann, Kay" <kay.mann@enron.com>`, "quoted")), kayMann},
		{"From has only angle brackets", string(fixture.Mail("<kay.mann@enron.com>", "brackets")), kayMann},
		{"address is in mixed case", string(fixture.Mail("Kay.Mann@ENRON.com", "letter case")), kayMann},
		{"address is surrounded by whitespace", string(fixture.Mail("  kay.mann@enron.com\t", "whitespace")), kayMann},

		// Line endings and the end of the message
		{"message is empty", "", ""},
		{"line ending is LF", "Subject: hi\nFrom: kay.mann@enron.com\n\nBody.\n", kayMann},
		{"message ends after From header", "From: kay.mann@enron.com\r\n", kayMann},
		{"message ends without line ending in From header", "From: kay.mann@enron.com", kayMann},
		{"message ends without line ending in other header", "Subject: hi", ""},
		{"message begins with empty line", "\r\nFrom: kay.mann@enron.com\r\n", ""},
		{"From is after headers ended by LF", "Subject: hi\n\nFrom: kay.mann@enron.com\n", ""},

		// Matching the header name
		{"header name is in lower case", "from: kay.mann@enron.com\r\n", kayMann},
		{"header name is in upper case", "FROM: kay.mann@enron.com\r\n", kayMann},
		{"no space after colon", "From:kay.mann@enron.com\r\n", kayMann},
		{"other header name ends with From", "X-From: other@enron.com\r\nFrom: kay.mann@enron.com\r\n", kayMann},
		{"other header value has From", "Subject: From: other@enron.com\r\nFrom: kay.mann@enron.com\r\n", kayMann},
		{"folded line of other header has From", "Subject: hi\r\n From: other@enron.com\r\nFrom: kay.mann@enron.com\r\n", kayMann},
		{"line has From without colon", "From other@enron.com\r\nFrom: kay.mann@enron.com\r\n", kayMann},
		{"line is shorter than header name", "Fro\r\nFrom: kay.mann@enron.com\r\n", kayMann},

		// Header value
		{"value is whitespace", "From: \t \r\n", ""},
		{"angle brackets are empty", "From: Kay Mann <>\r\n", ""},
		{"angle brackets have whitespace", "From: Kay Mann < \t>\r\n", ""},
		{"first From is empty", "From:\r\nFrom: second@enron.com\r\n", ""},
		{"closing angle bracket is missing", "From: Kay <kay.mann@enron.com\r\n", "kay <kay.mann@enron.com"},
		{"opening angle bracket is missing", "From: kay.mann@enron.com>\r\n", "kay.mann@enron.com>"},

		// Sender read limit
		{"From header has greatest length with CRLF", "From:" + longestSender + "\r\n", longestSender},
		{"From header has greatest length with LF", "From:" + longestSender + "\n", longestSender},
		{"From header has greatest length without line ending", "From:" + longestSender, longestSender},
		{"From header is too long by one byte", "From:" + longestSender + "x\r\n", ""},
		{"From header is too long because of display name", "From: " + strings.Repeat("x", maxFromHeaderBytes) + " <kay.mann@enron.com>\r\n", ""},
		{"first From is too long", "From:" + longestSender + "x\r\nFrom: second@enron.com\r\n", ""},
		{"other header is longer than From limit", "To: " + strings.Repeat("x", 2*maxFromHeaderBytes) + "\r\nFrom: kay.mann@enron.com\r\n", kayMann},

		// Message read limit
		{"From header ends at read limit", messageWithFromEndingAt(maxMessageReadBytes, "From: kay.mann@enron.com\r\n"), kayMann},
		{"From header is cut inside address", messageWithFromEndingAt(maxMessageReadBytes+len("com\r\n"), "From: kay.mann@enron.com\r\n"), ""},
		{"From header begins at read limit", messageWithFromEndingAt(maxMessageReadBytes+len("From: kay.mann@enron.com\r\n"), "From: kay.mann@enron.com\r\n"), ""},
		{"body goes past read limit", "From: kay.mann@enron.com\r\n\r\n" + strings.Repeat("x", 2*maxMessageReadBytes), kayMann},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := readSender(strings.NewReader(tt.message), newReadBuffer())
			if err != nil {
				t.Fatalf("readSender() error = %v, want nil", err)
			}
			if got != tt.want {
				t.Errorf("readSender() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReadSenderReadsAtMostReadLimit(t *testing.T) {
	tests := []struct {
		name    string
		message string
	}{
		{"one long line", strings.Repeat("x", 2*maxMessageReadBytes)},
		{"many short lines", strings.Repeat("X-Padding: x\r\n", maxMessageReadBytes/4)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			message := strings.NewReader(tt.message)

			got, err := readSender(message, newReadBuffer())

			if got != "" || err != nil {
				t.Errorf("readSender() = %q, %v, want empty sender and nil error", got, err)
			}
			if read := len(tt.message) - message.Len(); read > maxMessageReadBytes {
				t.Errorf("read %d bytes of message, want at most %d", read, maxMessageReadBytes)
			}
		})
	}
}

func TestReadSenderWithOneByteReads(t *testing.T) {
	message := iotest.OneByteReader(bytes.NewReader(fixture.Mail("kay.mann@enron.com", "slow")))

	got, err := readSender(message, newReadBuffer())

	if want := "kay.mann@enron.com"; got != want || err != nil {
		t.Errorf("readSender() = %q, %v, want %q and nil error", got, err, want)
	}
}

func TestReadSenderReturnsReadError(t *testing.T) {
	errRead := errors.New("read failed")

	tests := []struct {
		name string
		// beforeError is the content read before the error.
		beforeError string
	}{
		{"at beginning of message", ""},
		{"between headers", "Subject: hi\r\n"},
		{"inside From header", "From: kay.mann@enr"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			message := io.MultiReader(strings.NewReader(tt.beforeError), iotest.ErrReader(errRead))

			got, err := readSender(message, newReadBuffer())

			if !errors.Is(err, errRead) {
				t.Errorf("readSender() error = %v, want %v", err, errRead)
			}
			if got != "" {
				t.Errorf("readSender() = %q, want empty sender", got)
			}
		})
	}
}

// The unread rest of a message must not leak to the next one when they share
// a buffer.
func TestReadSenderReusesBuffer(t *testing.T) {
	buf := newReadBuffer()
	messages := []struct {
		message string
		want    string
	}{
		{"From: first@enron.com\r\nFrom: leaked@enron.com\r\n", "first@enron.com"},
		{"", ""},
		{"Subject: hi\r\n\r\nFrom: leaked@enron.com\r\n", ""},
		{strings.Repeat("x", 2*maxMessageReadBytes), ""},
		{"From: last@enron.com\r\n", "last@enron.com"},
	}

	for i, m := range messages {
		got, err := readSender(strings.NewReader(m.message), buf)
		if got != m.want || err != nil {
			t.Errorf("message %d: readSender() = %q, %v, want %q and nil error", i, got, err, m.want)
		}
	}
}

// newReadBuffer returns a buffer of the size that readSender requires.
func newReadBuffer() *bufio.Reader {
	return bufio.NewReaderSize(nil, maxMessageReadBytes)
}

// messageWithFromEndingAt returns a message having a padding header and then
// from, a From header with its line ending, whose last byte is the byte
// number end of the message. More headers and a body follow.
func messageWithFromEndingAt(end int, from string) string {
	const name, lineEnding = "X-Padding: ", "\r\n"
	padding := strings.Repeat("x", end-len(from)-len(name)-len(lineEnding))
	return name + padding + lineEnding + from + "Subject: hi\r\n\r\nBody.\r\n"
}
