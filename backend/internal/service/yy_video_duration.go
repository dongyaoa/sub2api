package service

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
)

const yyVideoRangeWindow = 16 << 10

// The provider's terminal response may omit media duration. Read the movie
// header using byte ranges so a trailing moov does not require fetching mdat.
func (s *OpenAIGatewayService) measureYYVideoDuration(ctx context.Context, account *Account, model, id string) (float64, error) {
	open := func(offset int64) (*http.Response, error) {
		return s.OpenYYVideoContentRange(ctx, account, model, id,
			fmt.Sprintf("bytes=%d-%d", offset, offset+yyVideoRangeWindow-1))
	}
	return measureVideoDuration(open)
}

func measureVideoDuration(open func(int64) (*http.Response, error)) (float64, error) {
	first, err := open(0)
	if err != nil {
		return 0, err
	}
	if first.StatusCode == http.StatusOK {
		defer func() { _ = first.Body.Close() }()
		// Some storage servers ignore Range. Stream forward with a bounded
		// budget instead of transferring an entire large file on each poll.
		return yyVideoMP4Duration(first.Body)
	}
	reader := &yyVideoRangeReader{open: open}
	err = reader.load(first, 0)
	_ = first.Body.Close()
	if err != nil {
		return 0, err
	}
	return yyMovieHeaderDuration(reader, reader.total)
}

type yyVideoRangeReader struct {
	open         func(int64) (*http.Response, error)
	data         []byte
	start, total int64
	requests     int
}

func (r *yyVideoRangeReader) load(resp *http.Response, offset int64) error {
	if resp.StatusCode != http.StatusPartialContent {
		return errors.New("video server did not return the requested byte range")
	}
	header := resp.Header.Get("Content-Range")
	span, totalText, ok := strings.Cut(strings.TrimPrefix(header, "bytes "), "/")
	startText, endText, spanOK := strings.Cut(span, "-")
	start, e1 := strconv.ParseInt(startText, 10, 64)
	end, e2 := strconv.ParseInt(endText, 10, 64)
	total, e3 := strconv.ParseInt(totalText, 10, 64)
	if !strings.HasPrefix(header, "bytes ") || !ok || !spanOK || e1 != nil || e2 != nil || e3 != nil ||
		start != offset || end < start || end-start >= yyVideoRangeWindow || end >= total || (r.total != 0 && total != r.total) {
		return errors.New("invalid video content range")
	}
	data := make([]byte, end-start+1)
	if _, err := io.ReadFull(resp.Body, data); err != nil {
		return err
	}
	r.data, r.start, r.total = data, start, total
	r.requests++
	return nil
}

func (r *yyVideoRangeReader) ReadAt(dst []byte, offset int64) (int, error) {
	if offset < 0 || offset > r.total-int64(len(dst)) {
		return 0, io.ErrUnexpectedEOF
	}
	done := 0
	for done < len(dst) {
		at := offset + int64(done)
		if at < r.start || at >= r.start+int64(len(r.data)) {
			if r.requests >= 16 || at > math.MaxInt64-yyVideoRangeWindow {
				return done, errors.New("video header exceeds the range probe budget")
			}
			resp, err := r.open(at)
			if err != nil {
				return done, err
			}
			err = r.load(resp, at)
			_ = resp.Body.Close()
			if err != nil {
				return done, err
			}
		}
		done += copy(dst[done:], r.data[at-r.start:])
	}
	return done, nil
}

type yyForwardVideoReader struct {
	body   io.Reader
	offset int64
}

func (r *yyForwardVideoReader) ReadAt(dst []byte, offset int64) (int, error) {
	if offset < r.offset || offset > (32<<20)-int64(len(dst)) {
		return 0, errors.New("video header exceeds the sequential probe budget")
	}
	if _, err := io.CopyN(io.Discard, r.body, offset-r.offset); err != nil {
		return 0, err
	}
	n, err := io.ReadFull(r.body, dst)
	r.offset = offset + int64(n)
	return n, err
}

func yyVideoMP4Duration(body io.Reader) (float64, error) {
	return yyMovieHeaderDuration(&yyForwardVideoReader{body: body}, math.MaxInt64)
}

// Read only top-level boxes and the immediate children of moov. Looking for
// "mvhd" in arbitrary bytes could mistake encoded media data for a timestamp.
func yyMovieHeaderDuration(r io.ReaderAt, end int64) (float64, error) {
	var header [32]byte
	inMovie := false
	for offset, boxes := int64(0), 0; offset < end && boxes < 512; boxes++ {
		if end-offset < 8 {
			return 0, io.ErrUnexpectedEOF
		}
		if _, err := r.ReadAt(header[:8], offset); err != nil {
			return 0, err
		}
		size := int64(binary.BigEndian.Uint32(header[:4]))
		kind := string(header[4:8])
		headerSize := int64(8)
		if size == 1 {
			if end-offset < 16 {
				return 0, io.ErrUnexpectedEOF
			}
			if _, err := r.ReadAt(header[:8], offset+8); err != nil {
				return 0, err
			}
			wide := binary.BigEndian.Uint64(header[:8])
			if wide > math.MaxInt64 {
				return 0, errors.New("invalid MP4 box size")
			}
			size, headerSize = int64(wide), 16
		} else if size == 0 {
			size = end - offset
		}
		if size < headerSize || size > end-offset {
			return 0, errors.New("invalid MP4 box boundaries")
		}
		payload := offset + headerSize
		if !inMovie && kind == "moov" {
			end, offset, inMovie = offset+size, payload, true
			continue
		}
		if inMovie && kind == "mvhd" {
			if size-headerSize < 20 {
				return 0, io.ErrUnexpectedEOF
			}
			if _, err := r.ReadAt(header[:20], payload); err != nil {
				return 0, err
			}
			var ticks uint64
			var scale uint32
			switch header[0] {
			case 0:
				scale = binary.BigEndian.Uint32(header[12:16])
				ticks = uint64(binary.BigEndian.Uint32(header[16:20]))
				if ticks == math.MaxUint32 {
					return 0, errors.New("MP4 movie duration is unspecified")
				}
			case 1:
				if size-headerSize < 32 {
					return 0, io.ErrUnexpectedEOF
				}
				if _, err := r.ReadAt(header[20:32], payload+20); err != nil {
					return 0, err
				}
				scale = binary.BigEndian.Uint32(header[20:24])
				ticks = binary.BigEndian.Uint64(header[24:32])
			default:
				return 0, errors.New("unsupported MP4 movie header version")
			}
			if scale == 0 || ticks == 0 || ticks == math.MaxUint64 {
				return 0, errors.New("invalid MP4 movie duration")
			}
			return float64(ticks) / float64(scale), nil
		}
		offset += size
	}
	return 0, errors.New("MP4 movie header not found")
}
