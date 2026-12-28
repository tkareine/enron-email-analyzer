// Package analyze counts the senders of the messages in an email archive.
package analyze

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/tkareine/enron-email-analyzer/internal/domain"
)

const (
	// maxMessageReadBytes is the greatest number of bytes to read of a message.
	maxMessageReadBytes = 64 * 1024
	// maxFromHeaderBytes is the greatest length of a From header in bytes,
	// without its line ending.
	maxFromHeaderBytes = 512
)

// ErrCorruptedArchive means that the content of an archive is invalid.
var ErrCorruptedArchive = errors.New("archive is corrupted")

var fromPrefix = []byte("From:")

// Archive reads a gzip tar archive in a streaming manner until its end, and
// returns its metrics. After each message, it calls onMessage with the
// metrics so far. It returns an error if the archive is corrupted, if ctx
// is canceled, or if onMessage returns an error. The error matches
// ErrCorruptedArchive only if the archive is corrupted.
func Archive(ctx context.Context, archive io.Reader, onMessage func(domain.AnalysisResult) error) (domain.AnalysisResult, error) {
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return domain.AnalysisResult{}, wrapReadError("read gzip header", err)
	}
	defer gz.Close()

	result := domain.AnalysisResult{CountsBySender: map[string]int64{}}
	tr := tar.NewReader(gz)
	// Reused, because an archive has a great number of messages.
	buf := bufio.NewReaderSize(nil, maxMessageReadBytes)
	for {
		if err := ctx.Err(); err != nil {
			return domain.AnalysisResult{}, err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return domain.AnalysisResult{}, wrapReadError("read tar entry", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}

		sender, err := readSender(tr, buf)
		if err != nil {
			return domain.AnalysisResult{}, wrapReadError("read message", err)
		}
		result.MessagesProcessed++
		if sender == "" {
			result.MessagesSkipped++
		} else {
			result.CountsBySender[sender]++
		}
		if err := onMessage(result); err != nil {
			return domain.AnalysisResult{}, err
		}
	}

	// The gzip checksum is at the end of the stream, after the last tar
	// entry.
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return domain.AnalysisResult{}, wrapReadError("read end of archive", err)
	}
	return result, nil
}

// wrapReadError wraps err, which is from reading an archive. If the content
// of the archive caused err, the result matches ErrCorruptedArchive, and its
// message is suitable for API clients. Otherwise, such as for an I/O error,
// the message begins with step, the failed step of reading.
func wrapReadError(step string, err error) error {
	var corruptInput flate.CorruptInputError
	if errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, gzip.ErrHeader) ||
		errors.Is(err, gzip.ErrChecksum) ||
		errors.Is(err, tar.ErrHeader) ||
		errors.As(err, &corruptInput) {
		return fmt.Errorf("%w: %w", ErrCorruptedArchive, err)
	}
	return fmt.Errorf("%s: %w", step, err)
}

// readSender returns the sender in the headers of message, or an empty
// string if the message has no usable sender. The size of buf must be at
// least maxMessageReadBytes.
func readSender(message io.Reader, buf *bufio.Reader) (string, error) {
	limited := &io.LimitedReader{R: message, N: maxMessageReadBytes}
	buf.Reset(limited)
	for {
		line, err := buf.ReadSlice('\n')
		if err != nil && err != io.EOF && !errors.Is(err, bufio.ErrBufferFull) {
			return "", err
		}
		if err != nil && limited.N <= 0 {
			return "", nil // The read limit cut the line.
		}
		line = bytes.TrimRight(line, "\r\n")
		if len(line) == 0 {
			return "", nil // End of headers or message
		}
		if len(line) >= len(fromPrefix) && bytes.EqualFold(line[:len(fromPrefix)], fromPrefix) {
			if len(line) > maxFromHeaderBytes {
				return "", nil
			}
			return normalizeSender(string(line[len(fromPrefix):])), nil
		}
		if err != nil {
			return "", nil
		}
	}
}

// normalizeSender returns the sender in the value of a From header.
func normalizeSender(value string) string {
	if _, rest, ok := strings.Cut(value, "<"); ok {
		if address, _, ok := strings.Cut(rest, ">"); ok {
			value = address
		}
	}
	// Postgres text rejects invalid UTF-8 and NUL bytes. strings.Map
	// replaces each invalid UTF-8 byte with unicode.ReplacementChar.
	return strings.Map(func(r rune) rune {
		if r == 0 {
			return unicode.ReplacementChar
		}
		return unicode.ToLower(r)
	}, strings.TrimSpace(value))
}
