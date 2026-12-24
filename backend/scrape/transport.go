package scrape

import (
	"compress/gzip"
	"compress/zlib"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

// decompressingTransport decodes response bodies when a request advertises
// Accept-Encoding explicitly. net/http only auto-decodes gzip when it added
// the header itself, so without this wrapper Chrome's br/zstd responses would
// reach the providers still compressed.
type decompressingTransport struct {
	next http.RoundTripper
}

func (t *decompressingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := t.next.RoundTrip(req)
	if err != nil || res == nil || res.Body == nil {
		return res, err
	}
	encodings, ok := contentEncodings(res.Header.Get("Content-Encoding"))
	if !ok || len(encodings) == 0 {
		return res, nil
	}
	body := res.Body
	for i := len(encodings) - 1; i >= 0; i-- {
		decoded, err := decodeBody(encodings[i], body)
		if err != nil {
			_ = body.Close()
			return nil, fmt.Errorf("scrape: decode %s response: %w", encodings[i], err)
		}
		body = decoded
	}
	res.Body = body
	res.Header.Del("Content-Encoding")
	res.Header.Del("Content-Length")
	res.ContentLength = -1
	res.Uncompressed = true
	return res, nil
}

func contentEncodings(value string) ([]string, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, true
	}
	var encodings []string
	for _, part := range strings.Split(value, ",") {
		encoding := strings.ToLower(strings.TrimSpace(part))
		switch encoding {
		case "":
			continue
		case "identity":
			continue
		case "gzip", "x-gzip", "deflate", "br", "zstd":
			encodings = append(encodings, encoding)
		default:
			// Unknown encodings are left untouched rather than failing a
			// request whose body the caller might not need to decode.
			return nil, false
		}
	}
	return encodings, true
}

func decodeBody(encoding string, body io.ReadCloser) (io.ReadCloser, error) {
	switch encoding {
	case "gzip", "x-gzip":
		reader, err := gzip.NewReader(body)
		if err != nil {
			return nil, err
		}
		return &layeredReadCloser{Reader: reader, first: reader.Close, last: body.Close}, nil
	case "deflate":
		reader, err := zlib.NewReader(body)
		if err != nil {
			return nil, err
		}
		return &layeredReadCloser{Reader: reader, first: reader.Close, last: body.Close}, nil
	case "br":
		return &layeredReadCloser{Reader: brotli.NewReader(body), last: body.Close}, nil
	case "zstd":
		decoder, err := zstd.NewReader(body, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return nil, err
		}
		return &layeredReadCloser{Reader: decoder, first: func() error { decoder.Close(); return nil }, last: body.Close}, nil
	default:
		return body, nil
	}
}

type layeredReadCloser struct {
	io.Reader
	first func() error
	last  func() error
}

func (r *layeredReadCloser) Close() error {
	var firstErr error
	if r.first != nil {
		firstErr = r.first()
	}
	if r.last != nil {
		if err := r.last(); firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func defaultTransport() *http.Transport {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Transport{
			Proxy:             http.ProxyFromEnvironment,
			ForceAttemptHTTP2: true,
			TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
		}
	}
	transport := base.Clone()
	transport.Proxy = http.ProxyFromEnvironment
	transport.ForceAttemptHTTP2 = true
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return transport
}
