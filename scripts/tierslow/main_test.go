package main

import (
	"reflect"
	"strings"
	"testing"
)

const stream = `{"Action":"output","Package":"p","Test":"TestSlowUnit","Output":"x\n"}
{"Action":"pass","Package":"p","Test":"TestSlowUnit","Elapsed":2.5}
{"Action":"output","Package":"p","Test":"TestSlowMarked","Output":"    tier: integration\n"}
{"Action":"pass","Package":"p","Test":"TestSlowMarked","Elapsed":9}
{"Action":"pass","Package":"p","Test":"TestFast","Elapsed":0.1}
{"Action":"pass","Package":"p","Test":"TestSlowUnit/sub","Elapsed":3}
{"Action":"pass","Package":"p"}
`

func TestSlow_UnmarkedSlowTestIsReported(t *testing.T) {
	got, err := Slow(strings.NewReader(stream), 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"p:TestSlowUnit"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
