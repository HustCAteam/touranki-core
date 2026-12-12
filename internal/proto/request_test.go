package proto_test

import (
	"errors"
	"math"
	"reflect"
	"strconv"
	"testing"

	"touranki-core/internal/model"
	"touranki-core/internal/proto"
)

func TestDecode_RespondValues(t *testing.T) {
	decode := func(value string) (proto.Decoded, error) {
		return proto.Decode([]byte(`{"protocol":1,"request_id":"r","game_id":"g","from":"p","action":{"type":"respond","prompt_id":"pr-1","value":` + value + `}}`))
	}
	for _, tc := range []struct {
		raw  string
		want model.OptionValue
	}{
		{`0`, model.OptionValue{Int: new(0)}},
		{`false`, model.OptionValue{Bool: new(false)}},
		{strconv.Itoa(math.MaxInt), model.OptionValue{Int: new(math.MaxInt)}},
		{`{"die":"d4","face":4}`, model.OptionValue{Dice: &model.DiceChoice{Die: model.DieD4, Face: 4}}},
		{`{"die":"d6","face":6}`, model.OptionValue{Dice: &model.DiceChoice{Die: model.DieD6, Face: 6}}},
	} {
		got, err := decode(tc.raw)
		if err != nil || !got.HasValue || !reflect.DeepEqual(got.Option, tc.want) {
			t.Errorf("value %s: got %+v, %v; want %+v", tc.raw, got.Option, err, tc.want)
		}
	}

	for _, raw := range []string{
		`null`, `""`, `[]`, `0.1`, `1.0`, `1e0`, `9223372036854775808`, `-9223372036854775809`,
		`{"die":"d4"}`, `{"face":1}`, `{"die":"d4","face":null}`, `{"die":"d4","face":"2"}`,
		`{"die":"d4","face":1.5}`, `{"die":"d6","face":2e0}`, `{"die":"d6","face":9223372036854775808}`,
		`{"die":"d4","face":0}`, `{"die":"d4","face":5}`, `{"die":"d6","face":-1}`,
		`{"die":"d6","face":7}`, `{"die":"d8","face":1}`,
		`"apply","params":{"d4":"1","d6":"2"}`,
	} {
		if _, err := decode(raw); !errors.Is(err, proto.BadRequest) {
			t.Errorf("value %s: got %v, want BadRequest", raw, err)
		}
	}
}
