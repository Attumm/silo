package s3api

import (
	"io"
	"runtime"
	"strings"
	"testing"
)

func FuzzAWSChunkedReaderNoGoroutineLeak(f *testing.F) {
	f.Add("5;chunk-signature=deadbeef\r\nhello\r\n0;chunk-signature=end\r\n\r\n", 64)
	f.Add("a\r\n0123456789\r\n0\r\n\r\n", 2)
	f.Add("fffffffffffffffff\r\nbad", 4)
	f.Add("-5\r\nneg", 8)
	f.Add("3\r\ntrunc", 10)
	f.Add("", 1)

	f.Fuzz(func(t *testing.T, payload string, maxRead int) {
		if maxRead <= 0 {
			maxRead = 1
		}
		if maxRead > 4096 {
			maxRead = 4096
		}
		before := runtime.NumGoroutine()
		r := NewAWSChunkedReader(strings.NewReader(payload))
		_, _ = io.ReadAll(io.LimitReader(r, int64(maxRead)))
		after := runtime.NumGoroutine()
		if after > before+1 {
			t.Fatalf("goroutine leak in awsChunkedReader: before=%d after=%d", before, after)
		}
	})
}
