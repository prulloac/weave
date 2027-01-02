package sqlite

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/prulloac/kumonosu/engine/codecs"
	"github.com/prulloac/kumonosu/engine/compression"
)

func encodeStoredBody(ctx context.Context, root, codec string, data []byte, timeout time.Duration) ([]byte, string, error) {
	if codec == "" {
		codec = string(compression.CodecZstd)
	}
	switch codec {
	case string(compression.CodecNone):
		return data, codec, nil
	case string(compression.CodecZstd):
		encoded, stored, err := compression.EncodeBlob(compression.CodecZstd, data)
		return encoded, string(stored), err
	default:
		encoded, err := codecs.New(root, timeout).Compress(ctx, codec, data)
		return encoded, codec, err
	}
}

func decodeStoredBody(ctx context.Context, root, codec string, data []byte, timeout time.Duration) ([]byte, error) {
	codec = strings.TrimSpace(codec)
	if codec == "" {
		codec = string(compression.CodecNone)
	}
	switch codec {
	case string(compression.CodecNone):
		return data, nil
	case string(compression.CodecZstd):
		decoded, err := compression.Decode(compression.CodecZstd, data)
		if err != nil {
			return nil, &codecs.Error{Code: "BODY_DECODE_FAILED", Message: err.Error()}
		}
		return decoded, nil
	default:
		decoded, err := codecs.New(root, timeout).Decompress(ctx, codec, data)
		if err == nil {
			return decoded, nil
		}
		var codecErr *codecs.Error
		if errors.As(err, &codecErr) {
			switch codecErr.Code {
			case "CODEC_NOT_FOUND", "CODEC_UNAVAILABLE":
				return nil, &codecs.Error{Code: "CODEC_UNAVAILABLE", Message: "stored codec unavailable: " + codec}
			case "CODEC_FAILED", "BODY_DECODE_FAILED":
				return nil, &codecs.Error{Code: "BODY_DECODE_FAILED", Message: codecErr.Message}
			default:
				return nil, err
			}
		}
		return nil, &codecs.Error{Code: "BODY_DECODE_FAILED", Message: err.Error()}
	}
}
