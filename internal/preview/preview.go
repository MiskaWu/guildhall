// Package preview turns a presentation into a PDF that a browser can draw. The
// work is done by a separate Gotenberg server (LibreOffice behind HTTP), which
// needs no network and no secrets of its own: the files it opens are not trusted.
package preview

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	// ErrUnreadable: the converter could not make a PDF of this file.
	ErrUnreadable = errors.New("the presentation cannot be converted")
	// ErrUnavailable: the converter did not answer in time; trying again may help.
	ErrUnavailable = errors.New("the converter is not available")
)

// Timeout is the longest one conversion takes, waiting for its turn included.
const Timeout = 60 * time.Second

const (
	maxPDF     = 32 << 20
	maxKept    = 64 << 20 // of PDFs in memory
	maxWaiting = 8        // files; each is held in memory until its turn
)

// Converter converts one file at a time, as LibreOffice does, and keeps the
// latest results in memory: a version never changes, so neither does its PDF.
// Nothing is stored; after a restart the first reader waits again.
type Converter struct {
	url    string
	client *http.Client
	turn   chan struct{}

	mu      sync.Mutex
	kept    []result // latest use last
	size    int
	running map[key]*job
}

type (
	key    [sha256.Size]byte
	result struct {
		key key
		pdf []byte
	}
	job struct {
		done chan struct{}
		pdf  []byte
		err  error
	}
)

// New uses the Gotenberg server at url, such as "http://converter:3000".
func New(url string) *Converter {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil // the files are private: they go to url and nowhere else
	return &Converter{
		url: strings.TrimSuffix(url, "/") + "/forms/libreoffice/convert",
		client: &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		turn:    make(chan struct{}, 1),
		running: map[key]*job{},
	}
}

// PDF has one page per slide, hidden slides included, in show order. Readers
// who ask for the same file share one conversion, and it goes on when they
// leave: they are likely to come back for it.
func (c *Converter) PDF(ctx context.Context, pptx []byte) ([]byte, error) {
	k := key(sha256.Sum256(pptx))
	c.mu.Lock()
	if i := slices.IndexFunc(c.kept, func(r result) bool { return r.key == k }); i >= 0 {
		r := c.kept[i]
		c.kept = append(slices.Delete(c.kept, i, i+1), r)
		c.mu.Unlock()
		return r.pdf, nil
	}
	j := c.running[k]
	if j == nil {
		if len(c.running) >= maxWaiting {
			c.mu.Unlock()
			return nil, fmt.Errorf("%w: %d files are waiting", ErrUnavailable, maxWaiting)
		}
		j = &job{done: make(chan struct{})}
		c.running[k] = j
		go c.run(context.WithoutCancel(ctx), k, j, pptx)
	}
	c.mu.Unlock()
	select {
	case <-j.done:
		return j.pdf, j.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *Converter) run(ctx context.Context, k key, j *job, pptx []byte) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	select {
	case c.turn <- struct{}{}:
		j.pdf, j.err = c.convert(ctx, pptx)
		<-c.turn
	case <-ctx.Done():
		j.err = fmt.Errorf("%w: its turn did not come", ErrUnavailable)
	}
	c.mu.Lock()
	delete(c.running, k)
	if j.err == nil {
		c.kept = append(c.kept, result{k, j.pdf})
		c.size += len(j.pdf)
		for c.size > maxKept {
			c.size -= len(c.kept[0].pdf)
			c.kept = slices.Delete(c.kept, 0, 1)
		}
	}
	c.mu.Unlock()
	close(j.done)
}

func (c *Converter) convert(ctx context.Context, pptx []byte) ([]byte, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	// The converter only needs to know what kind of file it is, not its name.
	file, err := form.CreateFormFile("files", "slides.pptx")
	if err == nil {
		_, err = file.Write(pptx)
	}
	if err = errors.Join(err, form.WriteField("exportHiddenSlides", "true"), form.Close()); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	pdf, err := io.ReadAll(io.LimitReader(resp.Body, maxPDF+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	case resp.StatusCode == http.StatusInternalServerError || resp.StatusCode == http.StatusBadRequest:
		// What Gotenberg answers when LibreOffice gives up on the file.
		return nil, fmt.Errorf("%w: status %d: %.200q", ErrUnreadable, resp.StatusCode, pdf)
	case resp.StatusCode != http.StatusOK || !bytes.HasPrefix(pdf, []byte("%PDF-")):
		return nil, fmt.Errorf("%w: status %d: %.200q", ErrUnavailable, resp.StatusCode, pdf)
	case len(pdf) > maxPDF:
		return nil, fmt.Errorf("%w: the PDF is larger than %d bytes", ErrUnreadable, maxPDF)
	}
	return pdf, nil
}
