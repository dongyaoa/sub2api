package service

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func yyTestBox(kind string, data []byte) []byte {
	box := make([]byte, 8+len(data))
	binary.BigEndian.PutUint32(box, uint32(len(box)))
	copy(box[4:8], kind)
	copy(box[8:], data)
	return box
}

func TestYYVideoMeasuresMovieDuration(t *testing.T) {
	for _, version := range []byte{0, 1} {
		mvhd := make([]byte, 32)
		mvhd[0] = version
		if version == 0 {
			binary.BigEndian.PutUint32(mvhd[12:], 1000)
			binary.BigEndian.PutUint32(mvhd[16:], 8250)
		} else {
			binary.BigEndian.PutUint32(mvhd[20:], 1000)
			binary.BigEndian.PutUint64(mvhd[24:], 8250)
		}
		moov := yyTestBox("moov", append(yyTestBox("free", []byte("test")), yyTestBox("mvhd", mvhd)...))
		file := append(yyTestBox("ftyp", []byte("isom")), yyTestBox("mdat", make([]byte, 2<<20))...)
		file = append(file, moov...)
		seconds, err := yyVideoMP4Duration(bytes.NewReader(file))
		require.NoError(t, err)
		require.Equal(t, 8.25, seconds)

		requests := 0
		reader := &yyVideoRangeReader{total: int64(len(file)), open: func(at int64) (*http.Response, error) {
			requests++
			end := min(int64(len(file)), at+yyVideoRangeWindow)
			return &http.Response{StatusCode: 206, Header: http.Header{"Content-Range": {fmt.Sprintf("bytes %d-%d/%d", at, end-1, len(file))}}, Body: io.NopCloser(bytes.NewReader(file[at:end]))}, nil
		}}
		seconds, err = yyMovieHeaderDuration(reader, reader.total)
		require.NoError(t, err)
		require.Equal(t, 8.25, seconds)
		require.Equal(t, 2, requests, "skip encoded media when moov follows mdat")
	}
}

func TestYYVideoRejectsUnknownContainerDuration(t *testing.T) {
	invalid := [][]byte{
		[]byte("html"),
		yyTestBox("mdat", yyTestBox("mvhd", make([]byte, 32))),
		yyTestBox("moov", yyTestBox("mvhd", []byte{0})),
		yyTestBox("moov", yyTestBox("mvhd", make([]byte, 20))),
	}
	for _, file := range invalid {
		_, err := yyVideoMP4Duration(bytes.NewReader(file))
		require.Error(t, err)
	}
}
