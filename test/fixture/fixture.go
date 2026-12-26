// Package fixture builds test input data in-memory.
package fixture

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const ArchiveFilename = "enron_mail_20150507.tar.gz"

var AnalysisCreatedAt = time.Date(2026, 12, 19, 16, 49, 9, 0, time.UTC)

// File is an entry of a tar archive.
type File struct {
	Name    string
	Content []byte
	// Typeflag is the type of the entry; zero means tar.TypeReg, a regular
	// file.
	Typeflag byte
	// Linkname is the target of the entry if it's a link.
	Linkname string
}

// Mail returns an email message sent by from.
func Mail(from, subject string) []byte {
	return fmt.Appendf(nil,
		"Message-ID: <%s@example.com>\r\n"+
			"Date: Mon, 14 May 2001 16:39:00 -0700 (PDT)\r\n"+
			"From: %s\r\n"+
			"To: someone@enron.com\r\n"+
			"Subject: %s\r\n"+
			"\r\n"+
			"Body of %s.\r\n",
		subject, from, subject, subject)
}

// Tar returns an uncompressed tar archive of files.
func Tar(t testing.TB, files ...File) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range files {
		typeflag := f.Typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		hdr := &tar.Header{
			Typeflag: typeflag,
			Name:     f.Name,
			Linkname: f.Linkname,
			Mode:     0o644,
			Size:     int64(len(f.Content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("fixture.Tar: write header: %v", err)
		}
		if _, err := tw.Write(f.Content); err != nil {
			t.Fatalf("fixture.Tar: write content: %v", err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("fixture.Tar: close: %v", err)
	}
	return buf.Bytes()
}

// Gzip returns data compressed with gzip.
func Gzip(t testing.TB, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatalf("fixture.Gzip: write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("fixture.Gzip: close: %v", err)
	}
	return buf.Bytes()
}

// TarGz returns a gzip-compressed tar archive of files.
func TarGz(t testing.TB, files ...File) []byte {
	t.Helper()
	return Gzip(t, Tar(t, files...))
}

// SmallArchive returns a valid email archive with a few messages, in the
// directory layout of the Enron archive.
func SmallArchive(t testing.TB) []byte {
	t.Helper()
	return TarGz(t,
		File{Name: "maildir/mann-k/inbox/1.", Content: Mail("kay.mann@enron.com", "first")},
		File{Name: "maildir/mann-k/inbox/2.", Content: Mail("Jeff Dasovich <jeff.dasovich@enron.com>", "second")},
		File{Name: "maildir/mann-k/sent/1.", Content: Mail("kay.mann@enron.com", "third")},
	)
}

// WriteFile writes data to the file name inside dir and returns the
// file's path.
func WriteFile(t testing.TB, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("fixture.WriteFile: %v", err)
	}
	return path
}
