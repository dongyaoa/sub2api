package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/util/responseheaders"
	"github.com/gin-gonic/gin"
)

// The handler must abort the HTTP stream if audio bytes have already been sent.
// Appending a JSON error or closing chunked transfer normally would present a
// truncated audio file as a successful download.
var ErrDeepSeekToolStreamInterrupted = errors.New("DeepSeek tool stream interrupted")

func writeDeepSeekStreamHeaders(c *gin.Context, resp *http.Response, filter *responseheaders.CompiledHeaderFilter) {
	responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, filter)
	c.Header("Content-Type", resp.Header.Get("Content-Type"))
	if resp.ContentLength > 0 {
		c.Header("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	c.Writer.WriteHeader(resp.StatusCode)
}

func (s *OpenAIGatewayService) streamDeepSeekAudio(ctx context.Context, c *gin.Context, resp *http.Response) error {
	buf := make([]byte, 32*1024)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if total == 0 {
				// Catch JSON error envelopes and HTML catch-all pages mislabeled as audio.
				prefix := bytes.TrimSpace(buf[:n])
				if (bytes.HasPrefix(prefix, []byte("{")) && bytes.Contains(prefix, []byte(`"error"`))) ||
					bytes.HasPrefix([]byte(http.DetectContentType(prefix)), []byte("text/html")) {
					return errors.New("upstream returned an error document instead of audio")
				}
				writeDeepSeekStreamHeaders(c, resp, s.responseHeaderFilter)
			}
			written, err := c.Writer.Write(buf[:n])
			if err != nil {
				return fmt.Errorf("%w: %w", ErrDeepSeekToolStreamInterrupted, err)
			}
			if written != n {
				return fmt.Errorf("%w: %w", ErrDeepSeekToolStreamInterrupted, io.ErrShortWrite)
			}
			total += int64(written)
			c.Writer.Flush()
		}
		if readErr != nil {
			if readErr == io.EOF && total > 0 && (resp.ContentLength <= 0 || resp.ContentLength == total) {
				return nil
			}
			if readErr == io.EOF {
				readErr = io.ErrUnexpectedEOF
			}
			if total > 0 {
				return fmt.Errorf("%w: %w", ErrDeepSeekToolStreamInterrupted, readErr)
			}
			return readErr
		}
	}
}

// Forward only the leading JSON whitespace during OCR. Later failures in the
// client socket must not stop the bounded upstream read that determines pages.
type deepSeekOCRKeepalive struct {
	c           *gin.Context
	resp        *http.Response
	filter      *responseheaders.CompiledHeaderFilter
	sent        int
	startedJSON bool
	writeErr    error
}

func (k *deepSeekOCRKeepalive) Write(chunk []byte) (int, error) {
	if k.startedJSON || k.writeErr != nil {
		return len(chunk), nil
	}
	prefix := len(chunk) - len(bytes.TrimLeft(chunk, " \t\r\n"))
	k.startedJSON = prefix < len(chunk)
	if prefix > 0 {
		if k.sent == 0 {
			writeDeepSeekStreamHeaders(k.c, k.resp, k.filter)
		}
		n, err := k.c.Writer.Write(chunk[:prefix])
		k.sent += n
		if err == nil && n < prefix {
			err = io.ErrShortWrite
		}
		k.writeErr = err
		if err == nil {
			k.c.Writer.Flush()
		}
	}
	return len(chunk), nil
}

func (k *deepSeekOCRKeepalive) finish(data []byte) error {
	if k.writeErr != nil {
		return k.writeErr
	}
	if k.sent == 0 {
		return writeBufferedUpstreamResponse(k.c, k.resp, data, k.filter)
	}
	n, err := k.c.Writer.Write(data[k.sent:])
	if err == nil && n < len(data)-k.sent {
		return io.ErrShortWrite
	}
	return err
}
