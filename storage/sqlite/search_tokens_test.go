package sqlite

import (
	"reflect"
	"testing"
)

func TestPostingsDeltaVarintRoundTrip(t *testing.T) {
	cases := [][]int32{
		nil,
		{0},
		{1, 2, 3},
		{0, 1, 127, 128, 16384, 100000},
		{5, 1000, 1001, 2000000},
	}
	for _, values := range cases {
		encoded := encodePostings(values)
		decoded := decodePostings(encoded)
		if len(values) == 0 && len(decoded) == 0 {
			continue
		}
		if !reflect.DeepEqual(decoded, values) {
			t.Fatalf("round trip %v = %v", values, decoded)
		}
		if len(values) > 1 && len(encoded) >= 4*len(values) {
			t.Fatalf("expected compact delta varint encoding for %v: %d bytes", values, len(encoded))
		}
	}
}

func TestDecodePostingsIgnoresTruncatedTail(t *testing.T) {
	encoded := encodePostings([]int32{1, 2, 300})
	if got := decodePostings(encoded[:len(encoded)-1]); len(got) == 0 {
		t.Fatalf("expected complete prefix, got %v", got)
	}
}
