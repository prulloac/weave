package compression_test

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/prulloac/kumonosu/engine/compression"
)

const fixtureHex = "28b52ffd64f8066501002402666978747572653a2064657465726d696e6973746963207a73746420626f64792e20015416052e9abe049f55fe54"

func fixtureBody() []byte {
	return []byte(strings.Repeat("fixture: deterministic zstd body. ", 60))
}

func fixtureBytes(t *testing.T) []byte {
	t.Helper()
	want, err := hex.DecodeString(fixtureHex)
	if err != nil {
		t.Fatal(err)
	}
	return want
}

func TestRoundTrip(t *testing.T) {
	bodies := map[string][]byte{
		"repetitive": []byte(strings.Repeat("compressible phrase. ", 200)),
		"mixed":      []byte("# Title\n\nSome prose with Unicode: héllo 世界.\n"),
	}
	for _, codec := range []compression.Codec{compression.CodecZstd} {
		for name, body := range bodies {
			encoded, stored, err := compression.Encode(codec, body, false)
			if err != nil {
				t.Fatalf("%s/%s encode: %v", codec, name, err)
			}
			decoded, err := compression.Decode(stored, encoded)
			if err != nil {
				t.Fatalf("%s/%s decode: %v", codec, name, err)
			}
			if string(decoded) != string(body) {
				t.Fatalf("%s/%s round trip mismatch", codec, name)
			}
		}
	}
}

func TestDeterminism(t *testing.T) {
	body := []byte(strings.Repeat("deterministic body. ", 300))
	for _, codec := range []compression.Codec{compression.CodecZstd} {
		first, _, err := compression.Encode(codec, body, false)
		if err != nil {
			t.Fatal(err)
		}
		second, _, err := compression.Encode(codec, body, false)
		if err != nil {
			t.Fatal(err)
		}
		if string(first) != string(second) {
			t.Fatalf("%s encoding is not deterministic", codec)
		}
	}
}

func TestThreshold(t *testing.T) {
	short := []byte(strings.Repeat("s", compression.Threshold-1))
	if encoded, codec, err := compression.Encode(compression.CodecZstd, short, false); err != nil {
		t.Fatal(err)
	} else if codec != compression.CodecNone || string(encoded) != string(short) {
		t.Fatalf("short body codec = %q", codec)
	}

	boundary := []byte(strings.Repeat("b", compression.Threshold))
	if _, codec, err := compression.Encode(compression.CodecZstd, boundary, false); err != nil {
		t.Fatal(err)
	} else if codec != compression.CodecZstd {
		t.Fatalf("boundary codec = %q", codec)
	}
}

func TestEncryptedBodiesStayVerbatim(t *testing.T) {
	body := []byte(strings.Repeat("ciphertext ", 300))
	encoded, codec, err := compression.Encode(compression.CodecZstd, body, true)
	if err != nil {
		t.Fatal(err)
	}
	if codec != compression.CodecNone || string(encoded) != string(body) {
		t.Fatalf("encrypted body codec = %q", codec)
	}
}

func TestDecodeFailures(t *testing.T) {
	if _, err := compression.Decode(compression.Codec("bogus"), []byte("x")); !errors.Is(err, compression.ErrDecode) {
		t.Fatalf("unknown codec: %v", err)
	}
	if _, err := compression.Decode(compression.CodecZstd, []byte{0x00}); !errors.Is(err, compression.ErrDecode) {
		t.Fatalf("corrupt zstd: %v", err)
	}
}

func TestDecodeErrorsUnchanged(t *testing.T) {
	fixture := fixtureBytes(t)
	tests := []struct {
		name  string
		codec compression.Codec
		blob  []byte
		want  string
	}{
		{
			name:  "unknown codec",
			codec: compression.Codec("bogus"),
			blob:  []byte("x"),
			want:  `body decode failed: unknown codec "bogus"`,
		},
		{
			name:  "empty zstd",
			codec: compression.CodecZstd,
			blob:  []byte{0x00},
			want:  "body decode failed: unexpected EOF",
		},
		{
			name:  "bad magic",
			codec: compression.CodecZstd,
			blob:  []byte("not zstd"),
			want:  "body decode failed: invalid input: magic number mismatch",
		},
		{
			name:  "truncated zstd",
			codec: compression.CodecZstd,
			blob:  fixture[:len(fixture)/2],
			want:  "body decode failed: unexpected EOF",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := compression.Decode(tc.codec, tc.blob)
			if !errors.Is(err, compression.ErrDecode) {
				t.Fatalf("error %v does not wrap ErrDecode", err)
			}
			if err.Error() != tc.want {
				t.Fatalf("error = %q, want %q", err, tc.want)
			}
		})
	}

	// A failed decode must not poison a pooled decoder.
	decoded, err := compression.Decode(compression.CodecZstd, fixture)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decoded, fixtureBody()) {
		t.Fatal("decode after failure mismatch")
	}
}

func TestEmptyAndEncodeBlob(t *testing.T) {
	if encoded, codec, err := compression.Encode(compression.CodecZstd, nil, false); err != nil {
		t.Fatal(err)
	} else if codec != compression.CodecNone || len(encoded) != 0 {
		t.Fatalf("empty body = (%q, %d), want (none, 0)", codec, len(encoded))
	}

	body := []byte(strings.Repeat("tiny body ", 20))
	encoded, codec, err := compression.EncodeBlob("", body)
	if err != nil {
		t.Fatal(err)
	}
	if codec != compression.CodecZstd {
		t.Fatalf("default EncodeBlob codec = %q", codec)
	}
	decoded, err := compression.Decode(codec, encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decoded, body) {
		t.Fatal("EncodeBlob round trip mismatch")
	}

	raw, codec, err := compression.EncodeBlob(compression.CodecNone, body)
	if err != nil {
		t.Fatal(err)
	}
	if codec != compression.CodecNone || !bytes.Equal(raw, body) {
		t.Fatalf("CodecNone EncodeBlob = (%q, %d bytes)", codec, len(raw))
	}
}

func TestDeterministicBytesFixture(t *testing.T) {
	body := fixtureBody()
	want := fixtureBytes(t)
	for i := 0; i < 3; i++ {
		encoded, codec, err := compression.Encode(compression.CodecZstd, body, false)
		if err != nil {
			t.Fatal(err)
		}
		if codec != compression.CodecZstd {
			t.Fatalf("iteration %d codec = %q", i, codec)
		}
		if !bytes.Equal(encoded, want) {
			t.Fatalf("iteration %d encoded bytes changed", i)
		}
	}

	blob, codec, err := compression.EncodeBlob(compression.CodecZstd, body)
	if err != nil {
		t.Fatal(err)
	}
	if codec != compression.CodecZstd || !bytes.Equal(blob, want) {
		t.Fatal("EncodeBlob bytes changed")
	}

	// Mutating a returned buffer must not affect later pooled encodes.
	blob[0] ^= 0xff
	next, _, err := compression.Encode(compression.CodecZstd, body, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(next, want) {
		t.Fatal("encoded output shares a reused pool buffer")
	}
}

func TestEncodeDecodeOutputsIndependent(t *testing.T) {
	body := []byte(strings.Repeat("independent output. ", 100))
	first, _, err := compression.Encode(compression.CodecZstd, body, false)
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := compression.Encode(compression.CodecZstd, body, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("encoding is not deterministic")
	}

	decoded, err := compression.Decode(compression.CodecZstd, second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decoded, body) {
		t.Fatal("round trip mismatch")
	}
	first[0] ^= 0xff
	decoded[0] ^= 0xff

	decodedAgain, err := compression.Decode(compression.CodecZstd, second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decodedAgain, body) {
		t.Fatal("decoded output shares a reused pool buffer")
	}
}

func TestConcurrentEncodeDecode(t *testing.T) {
	fixture := fixtureBody()
	wantFixture := fixtureBytes(t)
	bodies := [][]byte{
		fixture,
		[]byte(strings.Repeat("compressible phrase. ", 200)),
		[]byte(strings.Repeat("x", compression.Threshold+17)),
		[]byte(strings.Repeat("compressible phrase. ", 2000)),
	}
	const workers = 8
	const iterations = 20

	errCh := make(chan error, workers)
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				for j, body := range bodies {
					encoded, codec, err := compression.Encode(compression.CodecZstd, body, false)
					if err != nil {
						errCh <- fmt.Errorf("worker %d body %d encode: %w", worker, j, err)
						return
					}
					if codec != compression.CodecZstd {
						errCh <- fmt.Errorf("worker %d body %d codec = %q", worker, j, codec)
						return
					}
					decoded, err := compression.Decode(codec, encoded)
					if err != nil {
						errCh <- fmt.Errorf("worker %d body %d decode: %w", worker, j, err)
						return
					}
					if !bytes.Equal(decoded, body) {
						errCh <- fmt.Errorf("worker %d body %d round trip mismatch", worker, j)
						return
					}
				}
				encoded, codec, err := compression.EncodeBlob(compression.CodecZstd, fixture)
				if err != nil {
					errCh <- fmt.Errorf("worker %d fixture encode: %w", worker, err)
					return
				}
				if codec != compression.CodecZstd || !bytes.Equal(encoded, wantFixture) {
					errCh <- fmt.Errorf("worker %d fixture bytes changed", worker)
					return
				}
			}
		}(worker)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}

func BenchmarkEncodeZstd(b *testing.B) {
	body := fixtureBody()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := compression.Encode(compression.CodecZstd, body, false); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecodeZstd(b *testing.B) {
	body := fixtureBody()
	encoded, _, err := compression.Encode(compression.CodecZstd, body, false)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		decoded, err := compression.Decode(compression.CodecZstd, encoded)
		if err != nil {
			b.Fatal(err)
		}
		if len(decoded) != len(body) {
			b.Fatal("decoded length mismatch")
		}
	}
}
