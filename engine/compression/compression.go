// Package compression encodes and decodes stored document bodies.
package compression

import (
	"bytes"
	"errors"
	"fmt"
	"sync"

	"github.com/klauspost/compress/zstd"
	"github.com/pierrec/lz4/v4"
)

type zstdEncoderState struct {
	encoder *zstd.Encoder
	buffer  bytes.Buffer
}

var (
	zstdEncoderPool sync.Pool
	zstdDecoderPool sync.Pool
)

// Codec identifies one stored body encoding.
type Codec string

const (
	// CodecNone stores the body verbatim.
	CodecNone Codec = "none"
	// CodecZstd is the default codec.
	CodecZstd Codec = "zstd"
	// CodecLZ4 uses framed LZ4 compression.
	CodecLZ4 Codec = "lz4"
)

// Threshold is the minimum body size that may be compressed.
const Threshold = 1024

// ErrDecode reports a corrupt, truncated or unknown body codec.
var ErrDecode = errors.New("body decode failed")

// Valid reports whether codec is supported for new writes.
func Valid(codec string) bool {
	switch Codec(codec) {
	case CodecNone, CodecZstd, CodecLZ4:
		return true
	default:
		return false
	}
}

// Encode compresses body with codec unless it is encrypted, empty or shorter
// than Threshold. Short and encrypted bodies report CodecNone.
func Encode(codec Codec, body []byte, encrypted bool) ([]byte, Codec, error) {
	if encrypted || len(body) == 0 || len(body) < Threshold || codec == CodecNone {
		return body, CodecNone, nil
	}
	switch codec {
	case CodecZstd:
		encoded, err := encodeZstd(body)
		if err != nil {
			return nil, "", err
		}
		return encoded, CodecZstd, nil
	case CodecLZ4:
		encoded, err := encodeLZ4(body)
		if err != nil {
			return nil, "", err
		}
		return encoded, CodecLZ4, nil
	default:
		return nil, "", fmt.Errorf("unsupported codec %q", codec)
	}
}

// EncodeBlob compresses blob bytes with codec even when the result is larger.
func EncodeBlob(codec Codec, body []byte) ([]byte, Codec, error) {
	if codec == "" {
		codec = CodecZstd
	}
	switch codec {
	case CodecNone:
		return body, CodecNone, nil
	case CodecZstd:
		encoded, err := encodeZstd(body)
		if err != nil {
			return nil, "", err
		}
		return encoded, CodecZstd, nil
	case CodecLZ4:
		encoded, err := encodeLZ4(body)
		if err != nil {
			return nil, "", err
		}
		return encoded, CodecLZ4, nil
	default:
		return nil, "", fmt.Errorf("unsupported codec %q", codec)
	}
}

// Decode restores a stored body. Unknown codecs and corrupt blobs return
// ErrDecode without partial output.
func Decode(codec Codec, blob []byte) ([]byte, error) {
	switch codec {
	case CodecNone:
		return blob, nil
	case CodecZstd:
		decoded, err := decodeZstd(blob)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrDecode, err)
		}
		return decoded, nil
	case CodecLZ4:
		decoded, err := decodeLZ4(blob)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrDecode, err)
		}
		return decoded, nil
	default:
		return nil, fmt.Errorf("%w: unknown codec %q", ErrDecode, codec)
	}
}

func acquireZstdEncoder() (*zstdEncoderState, error) {
	if state, ok := zstdEncoderPool.Get().(*zstdEncoderState); ok && state != nil {
		state.buffer.Reset()
		state.encoder.Reset(&state.buffer)
		return state, nil
	}
	state := &zstdEncoderState{}
	encoder, err := zstd.NewWriter(
		&state.buffer,
		zstd.WithEncoderLevel(zstd.SpeedDefault),
		zstd.WithEncoderConcurrency(1),
	)
	if err != nil {
		return nil, err
	}
	state.encoder = encoder
	return state, nil
}

func encodeZstd(body []byte) ([]byte, error) {
	state, err := acquireZstdEncoder()
	if err != nil {
		return nil, err
	}
	if _, err := state.encoder.Write(body); err != nil {
		_ = state.encoder.Close()
		return nil, err
	}
	if err := state.encoder.Close(); err != nil {
		return nil, err
	}
	// The pooled buffer is reused, so callers must receive their own copy.
	encoded := append([]byte(nil), state.buffer.Bytes()...)
	state.buffer.Reset()
	zstdEncoderPool.Put(state)
	return encoded, nil
}

func acquireZstdDecoder() (*zstd.Decoder, error) {
	if decoder, ok := zstdDecoderPool.Get().(*zstd.Decoder); ok && decoder != nil {
		return decoder, nil
	}
	return zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
}

func decodeZstd(blob []byte) ([]byte, error) {
	decoder, err := acquireZstdDecoder()
	if err != nil {
		return nil, err
	}
	defer zstdDecoderPool.Put(decoder)
	// DecodeAll allocates a fresh destination when dst is nil, so the result
	// is independent of the decoder's internal state.
	return decoder.DecodeAll(blob, nil)
}

func encodeLZ4(body []byte) ([]byte, error) {
	var buffer bytes.Buffer
	writer := lz4.NewWriter(&buffer)
	if err := writer.Apply(
		lz4.BlockSizeOption(lz4.Block64Kb),
		lz4.ChecksumOption(false),
	); err != nil {
		return nil, err
	}
	if _, err := writer.Write(body); err != nil {
		_ = writer.Close()
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func decodeLZ4(blob []byte) ([]byte, error) {
	reader := lz4.NewReader(bytes.NewReader(blob))
	var buffer bytes.Buffer
	if _, err := buffer.ReadFrom(reader); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}
