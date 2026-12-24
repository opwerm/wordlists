package main

import (
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Source is one file somebody else made, at one version.
type Source struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"` // which reader takes it: wiktextract, pymorphy, sloleks, ordbank, frequency
	URL         string `json:"url"`
	SHA256      string `json:"sha256"` // of the file itself, not of its transport encoding
	Bytes       int64  `json:"bytes"`
	Attribution string `json:"attribution"`
	Version     string `json:"version"`
	Licence     string `json:"licence"` // SPDX
	LicenceURL  string `json:"licence_url"`
	PairsSHA256 string `json:"pairs_sha256"` // of pairs/<id>.tsv, what the reader takes out of it
}

func readSources() ([]Source, error) {
	b, err := os.ReadFile("sources.json")
	if err != nil {
		return nil, err
	}
	var s []Source
	return s, json.Unmarshal(b, &s)
}

func writeSources(s []Source) error {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", " ")
	if err := e.Encode(s); err != nil {
		return err
	}
	return os.WriteFile("sources.json", []byte(b.String()), 0o644)
}

// cached is where a source lies: a directory of its own, always gzipped, under a name of ours.
func cached(s Source) string { return filepath.Join("cache", s.ID, "file.gz") }

// open gives the bytes of a source.
func open(s Source) (io.ReadCloser, error) {
	f, err := os.Open(cached(s))
	if err != nil {
		return nil, err
	}
	z, err := gzip.NewReader(bufio.NewReaderSize(f, 1<<20))
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return struct {
		io.Reader
		io.Closer
	}{z, f}, nil
}

// fetch downloads what is missing. With pin it writes the checksum it saw into sources.json where there is none.
func fetch(ss []Source, only func(string) bool, pin bool) error {
	c := http.Client{Timeout: time.Hour}
	for i := range ss {
		s := &ss[i]
		if !only(s.ID) {
			continue
		}
		if _, err := os.Stat(cached(*s)); err == nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(cached(*s)), 0o755); err != nil {
			return err
		}
		req, err := http.NewRequest(http.MethodGet, s.URL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept-Encoding", "gzip")
		r, err := c.Do(req)
		if err != nil {
			return err
		}
		if r.StatusCode != http.StatusOK {
			return fmt.Errorf("%s: %s", s.ID, r.Status)
		}
		tmp := cached(*s) + ".part"
		out, err := os.Create(tmp)
		if err != nil {
			return err
		}
		h := sha256.New()
		var n int64
		if r.Header.Get("Content-Encoding") == "gzip" {
			z, err := gzip.NewReader(io.TeeReader(r.Body, out))
			if err != nil {
				return err
			}
			if n, err = io.Copy(h, z); err != nil {
				return fmt.Errorf("%s: %w", s.ID, err)
			}
			if _, err = io.Copy(out, r.Body); err != nil {
				return err
			}
		} else {
			z := gzip.NewWriter(out)
			if n, err = io.Copy(io.MultiWriter(h, z), r.Body); err != nil {
				return fmt.Errorf("%s: %w", s.ID, err)
			}
			if err = z.Close(); err != nil {
				return err
			}
		}
		if err = errors.Join(r.Body.Close(), out.Close()); err != nil {
			return err
		}
		sum := hex.EncodeToString(h.Sum(nil))
		switch {
		case s.SHA256 == "" && pin:
			s.SHA256, s.Bytes = sum, n
			if err = writeSources(ss); err != nil {
				return err
			}
		case s.SHA256 != sum:
			return fmt.Errorf("%s: the file at %s has the SHA-256 %s, and sources.json says %q: its owner changed it. Build from the pairs of the last release (README.md), or pin the new version", s.ID, s.URL, sum, s.SHA256)
		}
		if err = os.Rename(tmp, cached(*s)); err != nil {
			return err
		}
		fmt.Println("fetched", s.ID, n, sum)
	}
	return nil
}
