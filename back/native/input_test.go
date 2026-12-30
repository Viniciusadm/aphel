package native

import (
	"reflect"
	"testing"

	"aphel/payload"
	"aphel/record"
)

type choice string

type sample struct {
	Name   payload.Optional[string] `json:"name"`
	Kind   payload.Optional[choice] `json:"kind"`
	Price  payload.Optional[any]    `json:"price"`
	Active payload.Optional[bool]   `json:"active"`
	Absent payload.Optional[string] `json:"absent"`
	nested
}

type nested struct {
	City payload.Optional[string] `json:"city"`
}

func given[T any](value T) payload.Optional[T] { return payload.Optional[T]{Set: true, Value: &value} }

func TestInputOfKeepsOnlyWhatWasWritten(t *testing.T) {
	request := &sample{Name: payload.Optional[string]{Set: true}, Kind: given(choice("a")), Price: given[any](int64(3)), Active: given(true)}
	request.City = given("Santos")
	input := InputOf(&record.Entity{}, request, nil, nil)
	wanted := record.Values{"name": nil, "kind": "a", "price": int64(3), "active": true, "city": "Santos"}
	if !reflect.DeepEqual(input.Values, wanted) {
		t.Errorf("got %v", input.Values)
	}
	if input.Custom == nil {
		t.Error("the custom values are missing")
	}
}

func TestParsers(t *testing.T) {
	if _, err := Text(3)("água"); err == nil {
		t.Error("a long text was accepted")
	}
	if value, err := Text(4)("água"); err != nil || value != "água" {
		t.Errorf("got %v %v", value, err)
	}
	if _, err := Masked("cpf")("111.111.111-11"); err == nil {
		t.Error("an invalid identifier was accepted")
	}
}
