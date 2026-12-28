package base62

import "testing"

func TestEncode(t *testing.T) {
	for id, want := range map[uint64]string{
		0:                 "0000000",
		1:                 "0000001",
		9:                 "0000009",
		10:                "000000A",
		35:                "000000Z",
		36:                "000000a",
		61:                "000000z",
		62:                "0000010",
		3_521_614_606_207: "zzzzzzz",
	} {
		got, err := Encode(id)
		if err != nil || got != want {
			t.Errorf("Encode(%d) = %q, %v; want %q", id, got, err, want)
		}
		if !Valid(got) {
			t.Errorf("Valid(%q) = false", got)
		}
	}
	for _, id := range []uint64{3_521_614_606_208, 1<<64 - 1} {
		if got, err := Encode(id); err == nil {
			t.Errorf("Encode(%d) = %q, want an error", id, got)
		}
	}
}

func TestValid(t *testing.T) {
	for _, s := range []string{"", "abcdef", "abcdefgh", "abc-efg", "abc efg", "abcdef\n", "abcdeé", "abc/efg", "abc:efg", "abc@efg", "abc[efg", "abc`efg", "abc{efg"} {
		if Valid(s) {
			t.Errorf("Valid(%q) = true", s)
		}
	}
	if !Valid("myLink1") {
		t.Error(`Valid("myLink1") = false`)
	}
}
