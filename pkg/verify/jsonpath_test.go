package verify

import (
	"fmt"
	"reflect"
	"testing"

	validator "github.com/kamalyes/go-argus/validate"
)

// argusLookup 是基准实现：整体反序列化后再按路径取值
func argusLookup(body []byte, path string) (any, bool) {
	data, err := validator.ValidateJSONWithData(body)
	if err != nil {
		return nil, false
	}
	return validator.LookupJSONPath(data, path)
}

var jsonPathCorpus = []string{
	`{"code":0,"msg":"ok","data":{"id":36,"name":"张三","tags":["a","b"],"items":[{"x":1},{"x":2.5,"y":null}]}}`,
	`  {"a":{"b":{"c":[[1,2],[3,{"d":"e"}]]}}}  `,
	`{"dup":1,"dup":2,"s":"he said \"hi\" , } ]","esc\u0061pe":true}`,
	`[{"k":"v"},[],{},"str",12e3,-0.5,false,null]`,
	`{"empty":{},"arr":[],"n":null,"t":true,"big":12345678901234567890}`,
	`"just a string"`,
	`42`,
	`{"a":1,`,  // 非法
	`not json`, // 非法
	``,
}

var jsonPathCases = []string{
	"", "$", "$.", "code", "$.code", "$.msg", "$.data", "$.data.id", "$.data.name", "$.data.tags[0]", "$.data.tags[1]",
	"$.data.tags[2]", "$.data.tags[-1]", "$.data.items[1].x", "$.data.items[1].y", "$.data.items[0].y", "$.data.items[x]",
	"$.data.items[1]", "a.b.c[1][1].d", "a.b.c[0][1]", "a.b.c[1][5]", "$.dup", "$.s", "$.escape", "$..code", " $.code ",
	"[0].k", "[1]", "[3]", "[4]", "[7]", "[8]", "$.empty", "$.arr", "$.arr[0]", "$.n", "$.t", "$.big", "$.missing",
	"$.data.id.x", "$.code[0]", "[]", "$.data.tags[]", "$.data.tags[0][0]",
}

func TestLookupJSONPathMatchesArgus(t *testing.T) {
	for _, body := range jsonPathCorpus {
		for _, path := range jsonPathCases {
			want, wantOK := argusLookup([]byte(body), path)
			got, gotOK := lookupJSONPath([]byte(body), path)
			if wantOK != gotOK || !reflect.DeepEqual(want, got) {
				t.Errorf("body=%q path=%q: argus=(%v,%v) fast=(%v,%v)", body, path, want, wantOK, got, gotOK)
			}
		}
	}
}

func FuzzLookupJSONPath(f *testing.F) {
	for _, body := range jsonPathCorpus {
		for _, path := range []string{"$.data.items[1].x", "[0].k", "$.dup", "a.b.c[1][1].d", "$"} {
			f.Add(body, path)
		}
	}
	f.Fuzz(func(t *testing.T, body, path string) {
		want, wantOK := argusLookup([]byte(body), path)
		got, gotOK := lookupJSONPath([]byte(body), path)
		if wantOK != gotOK || !reflect.DeepEqual(want, got) {
			t.Fatalf("body=%q path=%q: argus=(%v,%v) fast=(%v,%v)", body, path, want, wantOK, got, gotOK)
		}
	})
}

func BenchmarkJSONPath(b *testing.B) {
	body := []byte(jsonPathCorpus[0])
	b.Run("argus", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			r := validator.ValidateJSONPath(body, "$.data.items[1].x", 2.5, validator.OpEqual)
			_ = r
		}
	})
	b.Run("fast", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			v, _ := lookupJSONPath(body, "$.data.items[1].x")
			_ = validator.CompareStrings(fmt.Sprint(v), fmt.Sprint(2.5), validator.OpEqual)
		}
	})
}
