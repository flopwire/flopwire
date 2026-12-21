package busproto

import (
	"flag"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

var updateRequestFields = flag.Bool("update-request-fields", false, "rewrite testdata/request-fields.txt")

// The server decodes a request strictly: one that carries a field the
// server does not know is refused whole (api.decode). A device upgraded
// before its server therefore breaks the request it adds a field to,
// unless the device leaves the field out or falls back when refused, as
// the wake reports of AckRequest do. This test fails when a request
// gains a field, so that the choice is made before the release.
func TestRequestFieldsAreReviewed(t *testing.T) {
	var got []string
	for _, v := range []any{SendRequest{}, PollRequest{}, ClaimRequest{}, AckRequest{}, AcceptRequest{}} {
		typ := reflect.TypeOf(v)
		requestFields(typ, typ.Name(), map[reflect.Type]bool{}, &got)
	}
	slices.Sort(got)
	const golden = "testdata/request-fields.txt"
	if *updateRequestFields {
		if err := os.WriteFile(golden, []byte(strings.Join(got, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Fields(string(raw))
	for _, f := range got {
		if !slices.Contains(want, f) {
			t.Errorf("request field %s is new: a server released before it refuses any request that carries it. "+
				"Make the device omit it or fall back when the server refuses it, then run "+
				"go test ./internal/busproto -run TestRequestFieldsAreReviewed -update-request-fields", f)
		}
	}
	for _, f := range want {
		if !slices.Contains(got, f) {
			t.Errorf("request field %s is gone from the code: rerun with -update-request-fields", f)
		}
	}
}

// requestFields appends the JSON path of every field a value of typ can
// carry, under prefix.
func requestFields(typ reflect.Type, prefix string, seen map[reflect.Type]bool, out *[]string) {
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Array || typ.Kind() == reflect.Map {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct || typ.PkgPath() != reflect.TypeOf(AckRequest{}).PkgPath() || seen[typ] {
		return
	}
	seen[typ] = true
	defer delete(seen, typ)
	for i := range typ.NumField() {
		f := typ.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		if f.Anonymous && f.Tag.Get("json") == "" {
			requestFields(f.Type, prefix, seen, out)
			continue
		}
		*out = append(*out, prefix+"."+name)
		requestFields(f.Type, prefix+"."+name, seen, out)
	}
}
