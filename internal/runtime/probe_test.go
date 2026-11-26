package runtime

import "testing"

func TestParseBytes(t *testing.T) {
	if got := parseBytes("31.5MiB"); got != 33030144 {
		t.Fatalf("parseBytes = %d", got)
	}
	if got := parseBytes("2GB"); got != 2000000000 {
		t.Fatalf("parseBytes decimal = %d", got)
	}
}

func TestCompactElapsed(t *testing.T) {
	cases := map[string]string{"06-11:55:44": "6d 11h", "02:17:09": "2h 17m", "09:12": "9m"}
	for input, want := range cases {
		if got := compactElapsed(input); got != want {
			t.Fatalf("compactElapsed(%q) = %q, want %q", input, got, want)
		}
	}
}
