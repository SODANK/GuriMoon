package main

import (
	"testing"

	"gurimoon/marshal"
	"gurimoon/server"
)

func TestBoundArgIntAcceptsBool(t *testing.T) {
	cs := &server.CallStream{ArgTuple: marshal.PyTuple{Items: []marshal.PyRep{
		marshal.PyBool{Value: true},
		marshal.PyBool{Value: false},
		marshal.PyInt{Value: 42},
		marshal.PyString{Value: "x"},
	}}}
	cases := []struct {
		idx  int
		want int64
	}{
		{0, 1},  // corp wallet: GetSharesByShareholder(True)
		{1, 0},  // personal wallet flag as bool
		{2, 42}, // plain int unchanged
		{3, 0},  // non-numeric
		{9, 0},  // out of range
	}
	for _, c := range cases {
		if got := boundArgInt(cs, c.idx); got != c.want {
			t.Errorf("boundArgInt(arg %d) = %d, want %d", c.idx, got, c.want)
		}
	}
}
